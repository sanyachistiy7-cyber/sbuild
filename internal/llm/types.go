package llm

import (
	"context"
	"encoding/json"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type EventType string

const (
	EventTextDelta     EventType = "text_delta"
	EventThinkingDelta EventType = "thinking_delta"
	EventToolCall      EventType = "tool_call"
	EventUsage         EventType = "usage"
	EventError         EventType = "error"
	EventDone          EventType = "done"
)

type Message struct {
	Role       Role
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
}

type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

type Request struct {
	Model        string
	Messages     []Message
	Tools        []ToolSpec
	Temperature  *float64
	TopP         *float64
	MaxTokens    *int
	ExtraHeaders map[string]string
	QueryParams  map[string]string
}

type Event struct {
	Type     EventType
	Text     string
	ToolCall *ToolCall
	Usage    *Usage
	Err      error
}

type Provider interface {
	ID() string
	Stream(ctx context.Context, req Request) (<-chan Event, error)
}

func ToolParamsJSON(spec ToolSpec) json.RawMessage {
	if spec.Parameters == nil {
		spec.Parameters = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	b, _ := json.Marshal(spec.Parameters)
	return b
}
