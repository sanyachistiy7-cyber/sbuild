package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"time"
)

type OpenAI struct {
	cfg HTTPConfig
}

func NewOpenAI(cfg HTTPConfig) *OpenAI {
	cfg.normalize()
	return &OpenAI{cfg: cfg}
}

func (p *OpenAI) ID() string { return "chat_completions" }

func (p *OpenAI) Stream(ctx context.Context, req Request) (<-chan Event, error) {
	body, err := buildChatBody(req)
	if err != nil {
		return nil, err
	}
	return StreamRetry(ctx, p.cfg.MaxRetries, func(ctx context.Context, out chan<- Event) error {
		return p.streamOnce(ctx, req, body, out)
	}), nil
}

func (p *OpenAI) streamOnce(ctx context.Context, req Request, body []byte, out chan<- Event) error {
	endpoint, err := url.Parse(JoinURL(p.cfg.BaseURL, "/chat/completions"))
	if err != nil {
		return err
	}
	q := endpoint.Query()
	for k, v := range req.QueryParams {
		q.Set(k, v)
	}
	endpoint.RawQuery = q.Encode()

	headers := map[string]string{}
	if p.cfg.APIKey != "" {
		headers["Authorization"] = "Bearer " + p.cfg.APIKey
	}
	for k, v := range req.ExtraHeaders {
		headers[k] = v
	}
	resp, err := doJSONStream(ctx, p.cfg.HTTPClient, "POST", endpoint.String(), body, headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseOpenAISSE(ctx, resp.Body, p.cfg.IdleTimeout, out)
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Stream      bool          `json:"stream"`
	Tools       []chatTool    `json:"tools,omitempty"`
	Temperature *float64      `json:"temperature,omitempty"`
	TopP        *float64      `json:"top_p,omitempty"`
	MaxTokens   *int          `json:"max_tokens,omitempty"`
	StreamOpts  *streamOpts   `json:"stream_options,omitempty"`
}

type streamOpts struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
}

type chatTool struct {
	Type     string         `json:"type"`
	Function chatToolFnSpec `json:"function"`
}

type chatToolFnSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type chatToolCall struct {
	Index    *int       `json:"index,omitempty"`
	ID       string     `json:"id,omitempty"`
	Type     string     `json:"type,omitempty"`
	Function chatFnCall `json:"function"`
}

type chatFnCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

func buildChatBody(req Request) ([]byte, error) {
	msgs := make([]chatMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		cm := chatMessage{Role: string(m.Role), Content: m.Content, ToolCallID: m.ToolCallID, Name: m.Name}
		for _, tc := range m.ToolCalls {
			cm.ToolCalls = append(cm.ToolCalls, chatToolCall{
				ID:   tc.ID,
				Type: "function",
				Function: chatFnCall{
					Name:      tc.Name,
					Arguments: tc.Arguments,
				},
			})
		}
		msgs = append(msgs, cm)
	}
	cr := chatRequest{
		Model:       req.Model,
		Messages:    msgs,
		Stream:      true,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		MaxTokens:   req.MaxTokens,
		StreamOpts:  &streamOpts{IncludeUsage: true},
	}
	for _, t := range req.Tools {
		cr.Tools = append(cr.Tools, chatTool{
			Type: "function",
			Function: chatToolFnSpec{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  ToolParamsJSON(t),
			},
		})
	}
	return json.Marshal(cr)
}

type sseChunk struct {
	Choices []struct {
		Delta struct {
			Content          string         `json:"content"`
			ReasoningContent string         `json:"reasoning_content"`
			ToolCalls        []chatToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseOpenAISSE(ctx context.Context, r io.Reader, idle time.Duration, out chan<- Event) error {
	acc := map[int]*ToolCall{}
	done := false
	err := readSSE(ctx, r, idle, func(event, data string) error {
		if data == "[DONE]" {
			flushTools(acc, out)
			out <- Event{Type: EventDone}
			done = true
			return errSSEStop
		}
		var chunk sseChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return fmt.Errorf("llm: %s", chunk.Error.Message)
		}
		if chunk.Usage != nil {
			out <- Event{Type: EventUsage, Usage: &Usage{
				PromptTokens:     chunk.Usage.PromptTokens,
				CompletionTokens: chunk.Usage.CompletionTokens,
				TotalTokens:      chunk.Usage.TotalTokens,
			}}
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				out <- Event{Type: EventTextDelta, Text: ch.Delta.Content}
			}
			if ch.Delta.ReasoningContent != "" {
				out <- Event{Type: EventThinkingDelta, Text: ch.Delta.ReasoningContent}
			}
			for _, tc := range ch.Delta.ToolCalls {
				idx := 0
				if tc.Index != nil {
					idx = *tc.Index
				}
				cur := acc[idx]
				if cur == nil {
					cur = &ToolCall{}
					acc[idx] = cur
				}
				if tc.ID != "" {
					cur.ID = tc.ID
				}
				if tc.Function.Name != "" {
					cur.Name += tc.Function.Name
				}
				if tc.Function.Arguments != "" {
					cur.Arguments += tc.Function.Arguments
				}
			}
		}
		return nil
	})
	if done {
		return nil
	}
	if err != nil {
		return err
	}
	flushTools(acc, out)
	out <- Event{Type: EventDone}
	return nil
}

func flushTools(acc map[int]*ToolCall, out chan<- Event) {
	if len(acc) == 0 {
		return
	}
	max := -1
	for i := range acc {
		if i > max {
			max = i
		}
	}
	for i := 0; i <= max; i++ {
		tc := acc[i]
		if tc == nil {
			continue
		}
		if tc.ID == "" {
			tc.ID = fmt.Sprintf("call_%d", i)
		}
		cp := *tc
		out <- Event{Type: EventToolCall, ToolCall: &cp}
	}
}

type OpenAIConfig = HTTPConfig

func parseSSE(ctx context.Context, r io.Reader, idle time.Duration, out chan<- Event) error {
	return parseOpenAISSE(ctx, r, idle, out)
}
