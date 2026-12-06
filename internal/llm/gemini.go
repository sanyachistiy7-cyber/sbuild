package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"time"
)

type Gemini struct {
	cfg HTTPConfig
}

func NewGemini(cfg HTTPConfig) *Gemini {
	cfg.normalize()
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	return &Gemini{cfg: cfg}
}

func (p *Gemini) ID() string { return "gemini" }

func (p *Gemini) Stream(ctx context.Context, req Request) (<-chan Event, error) {
	body, err := buildGeminiBody(req)
	if err != nil {
		return nil, err
	}
	return StreamRetry(ctx, p.cfg.MaxRetries, func(ctx context.Context, out chan<- Event) error {
		return p.streamOnce(ctx, req, body, out)
	}), nil
}

func (p *Gemini) streamOnce(ctx context.Context, req Request, body []byte, out chan<- Event) error {
	path := "/models/" + url.PathEscape(req.Model) + ":streamGenerateContent"
	endpoint, err := url.Parse(JoinURL(p.cfg.BaseURL, path))
	if err != nil {
		return err
	}
	q := endpoint.Query()
	q.Set("alt", "sse")
	if p.cfg.APIKey != "" {
		q.Set("key", p.cfg.APIKey)
	}
	for k, v := range req.QueryParams {
		q.Set(k, v)
	}
	endpoint.RawQuery = q.Encode()
	headers := map[string]string{}
	if p.cfg.APIKey != "" {
		headers["x-goog-api-key"] = p.cfg.APIKey
	}
	for k, v := range req.ExtraHeaders {
		headers[k] = v
	}
	resp, err := doJSONStream(ctx, p.cfg.HTTPClient, "POST", endpoint.String(), body, headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return parseGeminiSSE(ctx, resp.Body, p.cfg.IdleTimeout, out)
}

type gemReq struct {
	Contents          []gemContent  `json:"contents"`
	SystemInstruction *gemContent   `json:"systemInstruction,omitempty"`
	Tools             []gemToolWrap `json:"tools,omitempty"`
	GenerationConfig  *gemGenConfig `json:"generationConfig,omitempty"`
}

type gemGenConfig struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	TopP            *float64 `json:"topP,omitempty"`
	MaxOutputTokens *int     `json:"maxOutputTokens,omitempty"`
}

type gemContent struct {
	Role  string    `json:"role,omitempty"`
	Parts []gemPart `json:"parts"`
}

type gemPart struct {
	Text             string           `json:"text,omitempty"`
	FunctionCall     *gemFunctionCall `json:"functionCall,omitempty"`
	FunctionResponse *gemFunctionResp `json:"functionResponse,omitempty"`
}

type gemFunctionCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}

type gemFunctionResp struct {
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type gemToolWrap struct {
	FunctionDeclarations []gemFnDecl `json:"functionDeclarations"`
}

type gemFnDecl struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

func buildGeminiBody(req Request) ([]byte, error) {
	system, msgs := splitSystem(req.Messages)
	body := gemReq{}
	if system != "" {
		body.SystemInstruction = &gemContent{Parts: []gemPart{{Text: system}}}
	}
	var cur *gemContent
	flush := func() {
		if cur != nil && len(cur.Parts) > 0 {
			body.Contents = append(body.Contents, *cur)
		}
		cur = nil
	}
	for _, m := range msgs {
		switch m.Role {
		case RoleAssistant:
			flush()
			cur = &gemContent{Role: "model"}
			if m.Content != "" {
				cur.Parts = append(cur.Parts, gemPart{Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				var args map[string]any
				_ = json.Unmarshal([]byte(tc.Arguments), &args)
				cur.Parts = append(cur.Parts, gemPart{FunctionCall: &gemFunctionCall{Name: tc.Name, Args: args}})
			}
			flush()
		case RoleTool:
			if cur == nil || cur.Role != "user" {
				flush()
				cur = &gemContent{Role: "user"}
			}
			cur.Parts = append(cur.Parts, gemPart{FunctionResponse: &gemFunctionResp{
				Name:     m.Name,
				Response: map[string]any{"content": m.Content},
			}})
		default:
			if cur == nil || cur.Role != "user" {
				flush()
				cur = &gemContent{Role: "user"}
			}
			if m.Content != "" {
				cur.Parts = append(cur.Parts, gemPart{Text: m.Content})
			}
		}
	}
	flush()
	if len(body.Contents) == 0 {
		body.Contents = []gemContent{{Role: "user", Parts: []gemPart{{Text: ""}}}}
	}
	if req.Temperature != nil || req.TopP != nil || req.MaxTokens != nil {
		body.GenerationConfig = &gemGenConfig{
			Temperature:     req.Temperature,
			TopP:            req.TopP,
			MaxOutputTokens: req.MaxTokens,
		}
	}
	if len(req.Tools) > 0 {
		wrap := gemToolWrap{}
		for _, t := range req.Tools {
			params := t.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			wrap.FunctionDeclarations = append(wrap.FunctionDeclarations, gemFnDecl{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			})
		}
		body.Tools = []gemToolWrap{wrap}
	}
	return json.Marshal(body)
}

type gemChunk struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text         string `json:"text"`
				Thought      bool   `json:"thought"`
				FunctionCall *struct {
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata *struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseGeminiSSE(ctx context.Context, r io.Reader, idle time.Duration, out chan<- Event) error {
	n := 0
	err := readSSE(ctx, r, idle, func(event, data string) error {
		if data == "" || data == "[DONE]" {
			return nil
		}
		var chunk gemChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return fmt.Errorf("llm: %s", chunk.Error.Message)
		}
		if chunk.UsageMetadata != nil {
			out <- Event{Type: EventUsage, Usage: &Usage{
				PromptTokens:     chunk.UsageMetadata.PromptTokenCount,
				CompletionTokens: chunk.UsageMetadata.CandidatesTokenCount,
				TotalTokens:      chunk.UsageMetadata.TotalTokenCount,
			}}
		}
		for _, c := range chunk.Candidates {
			for _, part := range c.Content.Parts {
				if part.FunctionCall != nil {
					args := string(part.FunctionCall.Args)
					if args == "" {
						args = "{}"
					}
					n++
					out <- Event{Type: EventToolCall, ToolCall: &ToolCall{
						ID:        fmt.Sprintf("call_%d", n),
						Name:      part.FunctionCall.Name,
						Arguments: args,
					}}
					continue
				}
				if part.Text == "" {
					continue
				}
				if part.Thought {
					out <- Event{Type: EventThinkingDelta, Text: part.Text}
				} else {
					out <- Event{Type: EventTextDelta, Text: part.Text}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	out <- Event{Type: EventDone}
	return nil
}
