package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sanyachistiy7-cyber/sbuild/internal/memory"
)

type MemorySearch struct {
	Store *memory.Store
}

func (t *MemorySearch) Name() string   { return "memory_search" }
func (t *MemorySearch) ReadOnly() bool { return true }
func (t *MemorySearch) Description() string {
	return "Search saved user and project memory. Use for conventions and decisions from earlier sessions."
}
func (t *MemorySearch) Schema() map[string]any {
	return objectSchema(map[string]any{
		"query": map[string]any{"type": "string"},
	}, []string{"query"})
}
func (t *MemorySearch) Exec(ctx context.Context, args json.RawMessage) Result {
	q, err := strArg(args, "query")
	if err != nil {
		return Result{Error: err}
	}
	if t.Store == nil {
		return Result{Content: "memory is disabled"}
	}
	return Result{Content: t.Store.Search(q, intArg(args, "limit", 8))}
}

type MemoryWrite struct {
	Store *memory.Store
}

func (t *MemoryWrite) Name() string   { return "memory_write" }
func (t *MemoryWrite) ReadOnly() bool { return true }
func (t *MemoryWrite) Description() string {
	return "Save a durable note to user or project memory. scope=user|project, mode=append|replace."
}
func (t *MemoryWrite) Schema() map[string]any {
	return objectSchema(map[string]any{
		"scope":   map[string]any{"type": "string", "enum": []string{"user", "project"}},
		"content": map[string]any{"type": "string"},
		"mode":    map[string]any{"type": "string", "enum": []string{"append", "replace"}},
	}, []string{"content"})
}
func (t *MemoryWrite) Exec(ctx context.Context, args json.RawMessage) Result {
	content, err := strArg(args, "content")
	if err != nil {
		return Result{Error: err}
	}
	scope, _ := strArg(args, "scope")
	if scope == "" {
		scope = "project"
	}
	mode, _ := strArg(args, "mode")
	if mode == "" {
		mode = "append"
	}
	if t.Store == nil {
		return Result{Error: fmt.Errorf("memory is disabled")}
	}
	msg, err := t.Store.Write(scope, content, mode)
	if err != nil {
		return Result{Error: err}
	}
	return Result{Content: msg}
}
