package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/sanyachistiy7-cyber/sbuild/internal/llm"
)

type Result struct {
	Content string
	Error   error
}

type Tool interface {
	Name() string
	Description() string
	Schema() map[string]any
	ReadOnly() bool
	Exec(ctx context.Context, args json.RawMessage) Result
}

type Registry struct {
	tools map[string]Tool
}

func NewRegistry(ts ...Tool) *Registry {
	r := &Registry{tools: map[string]Tool{}}
	for _, t := range ts {
		r.tools[t.Name()] = t
	}
	return r
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

func (r *Registry) Add(t Tool) {
	if r.tools == nil {
		r.tools = map[string]Tool{}
	}
	r.tools[t.Name()] = t
}

func (r *Registry) Specs() []llm.ToolSpec {
	names := make([]string, 0, len(r.tools))
	for n := range r.tools {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]llm.ToolSpec, 0, len(names))
	for _, n := range names {
		t := r.tools[n]
		out = append(out, llm.ToolSpec{
			Name:        t.Name(),
			Description: t.Description(),
			Parameters:  t.Schema(),
		})
	}
	return out
}

func (r *Registry) Exec(ctx context.Context, name string, args json.RawMessage) Result {
	t, ok := r.tools[name]
	if !ok {
		return Result{Error: fmt.Errorf("unknown tool %q", name)}
	}
	return t.Exec(ctx, args)
}

func objectSchema(props map[string]any, required []string) map[string]any {
	s := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func strArg(raw json.RawMessage, key string) (string, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", fmt.Errorf("invalid json arguments: %w", err)
	}
	v, ok := m[key]
	if !ok || v == nil {
		return "", fmt.Errorf("missing %s", key)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return s, nil
}

func intArg(raw json.RawMessage, key string, def int) int {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return def
	}
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return def
	}
}

func boolArg(raw json.RawMessage, key string, def bool) bool {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return def
	}
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}
