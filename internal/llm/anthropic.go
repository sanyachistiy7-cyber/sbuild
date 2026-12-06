package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

type Anthropic struct {
	cfg HTTPConfig
}

func NewAnthropic(cfg HTTPConfig) *Anthropic {
	cfg.normalize()
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.anthropic.com"
	}
	return &Anthropic{cfg: cfg}
}

func (p *Anthropic) ID() string { return "messages" }

func (p *Anthropic) Stream(ctx context.Context, req Request) (<-chan Event, error) {
	body, err := buildAnthropicBody(req)
	if err != nil {
		return nil, err
	}
	return StreamRetry(ctx, p.cfg.MaxRetries, func(ctx context.Context, out chan<- Event) error {
		return p.streamOnce(ctx, req, body, out)
	}), nil
}

func (p *Anthropic) streamOnce(ctx context.Context, req Request, body []byte, out chan<- Event) error {
	headers := map[string]string{
		"anthropic-version": "2023-06-01",
	}
	if p.cfg.APIKey != "" {
		headers["x-api-key"] = p.cfg.APIKey
	}
	for k, v := range req.ExtraHeaders {
		headers[k] = v
	}
	url := JoinURL(p.cfg.BaseURL, "/v1/messages")
	resp, err := doJSONStream(ctx, p.cfg.HTTPClient, "POST", url, body, headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseAnthropicSSE(ctx, resp.Body, p.cfg.IdleTimeout, out)
}

type antReq struct {
	Model       string       `json:"model"`
	MaxTokens   int          `json:"max_tokens"`
	Stream      bool         `json:"stream"`
	System      string       `json:"system,omitempty"`
	Messages    []antMessage `json:"messages"`
	Tools       []antTool    `json:"tools,omitempty"`
	Temperature *float64     `json:"temperature,omitempty"`
	TopP        *float64     `json:"top_p,omitempty"`
}

type antMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type antTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type antBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

func buildAnthropicBody(req Request) ([]byte, error) {
	system, msgs := splitSystem(req.Messages)
	outMsgs := make([]antMessage, 0, len(msgs))
	var pendingTools []antBlock
	flushTools := func() {
		if len(pendingTools) == 0 {
			return
		}
		outMsgs = append(outMsgs, antMessage{Role: "user", Content: pendingTools})
		pendingTools = nil
	}
	for _, m := range msgs {
		switch m.Role {
		case RoleTool:
			pendingTools = append(pendingTools, antBlock{
				Type:      "tool_result",
				ToolUseID: m.ToolCallID,
				Content:   m.Content,
			})
		case RoleAssistant:
			flushTools()
			var blocks []antBlock
			if m.Content != "" {
				blocks = append(blocks, antBlock{Type: "text", Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				input := json.RawMessage(tc.Arguments)
				if !json.Valid(input) {
					input = json.RawMessage(`{}`)
				}
				blocks = append(blocks, antBlock{
					Type:  "tool_use",
					ID:    tc.ID,
					Name:  tc.Name,
					Input: input,
				})
			}
			if len(blocks) == 0 {
				blocks = append(blocks, antBlock{Type: "text", Text: ""})
			}
			outMsgs = append(outMsgs, antMessage{Role: "assistant", Content: blocks})
		default:
			flushTools()
			role := "user"
			if m.Role == RoleAssistant {
				role = "assistant"
			}
			outMsgs = append(outMsgs, antMessage{Role: role, Content: m.Content})
		}
	}
	flushTools()
	if len(outMsgs) == 0 {
		outMsgs = append(outMsgs, antMessage{Role: "user", Content: ""})
	}
	maxTok := 8192
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		maxTok = *req.MaxTokens
	}
	body := antReq{
		Model:       req.Model,
		MaxTokens:   maxTok,
		Stream:      true,
		System:      system,
		Messages:    outMsgs,
		Temperature: req.Temperature,
		TopP:        req.TopP,
	}
	for _, t := range req.Tools {
		body.Tools = append(body.Tools, antTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: ToolParamsJSON(t),
		})
	}
	return json.Marshal(body)
}

func splitSystem(msgs []Message) (string, []Message) {
	var sys []string
	var rest []Message
	for _, m := range msgs {
		if m.Role == RoleSystem {
			if m.Content != "" {
				sys = append(sys, m.Content)
			}
			continue
		}
		rest = append(rest, m)
	}
	return joinNonEmpty(sys, "\n\n"), rest
}

func joinNonEmpty(parts []string, sep string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += sep
		}
		out += p
	}
	return out
}

type antEvent struct {
	Type         string `json:"type"`
	Index        int    `json:"index"`
	ContentBlock *struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
		Text string `json:"text"`
	} `json:"content_block"`
	Delta *struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
		Thinking    string `json:"thinking"`
	} `json:"delta"`
	Usage *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Message *struct {
		Usage *struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseAnthropicSSE(ctx context.Context, r io.Reader, idle time.Duration, out chan<- Event) error {
	acc := map[int]*ToolCall{}
	done := false
	err := readSSE(ctx, r, idle, func(event, data string) error {
		if data == "" {
			return nil
		}
		var ev antEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil
		}
		if ev.Type == "" {
			ev.Type = event
		}
		switch ev.Type {
		case "error":
			msg := "anthropic error"
			if ev.Error != nil && ev.Error.Message != "" {
				msg = ev.Error.Message
			}
			return fmt.Errorf("llm: %s", msg)
		case "content_block_start":
			if ev.ContentBlock != nil && ev.ContentBlock.Type == "tool_use" {
				acc[ev.Index] = &ToolCall{ID: ev.ContentBlock.ID, Name: ev.ContentBlock.Name}
			}
		case "content_block_delta":
			if ev.Delta == nil {
				return nil
			}
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" {
					out <- Event{Type: EventTextDelta, Text: ev.Delta.Text}
				}
			case "thinking_delta":
				if ev.Delta.Thinking != "" {
					out <- Event{Type: EventThinkingDelta, Text: ev.Delta.Thinking}
				}
			case "input_json_delta":
				cur := acc[ev.Index]
				if cur == nil {
					cur = &ToolCall{}
					acc[ev.Index] = cur
				}
				cur.Arguments += ev.Delta.PartialJSON
			}
		case "message_delta":
			if ev.Usage != nil {
				out <- Event{Type: EventUsage, Usage: &Usage{
					PromptTokens:     ev.Usage.InputTokens,
					CompletionTokens: ev.Usage.OutputTokens,
					TotalTokens:      ev.Usage.InputTokens + ev.Usage.OutputTokens,
				}}
			}
		case "message_start":
			if ev.Message != nil && ev.Message.Usage != nil {
				out <- Event{Type: EventUsage, Usage: &Usage{
					PromptTokens: ev.Message.Usage.InputTokens,
				}}
			}
		case "message_stop":
			flushTools(acc, out)
			out <- Event{Type: EventDone}
			done = true
			return errSSEStop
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
