package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

type TodoStatus string

const (
	TodoPending    TodoStatus = "pending"
	TodoInProgress TodoStatus = "in_progress"
	TodoCompleted  TodoStatus = "completed"
	TodoCancelled  TodoStatus = "cancelled"
)

type Todo struct {
	ID      string     `json:"id"`
	Content string     `json:"content"`
	Status  TodoStatus `json:"status"`
}

type TodoWrite struct {
	mu    sync.Mutex
	items []Todo
}

func (t *TodoWrite) Name() string   { return "todo_write" }
func (t *TodoWrite) ReadOnly() bool { return true }
func (t *TodoWrite) Description() string {
	return "Create or update the in-session task list. Send the full list each time (merge by id)."
}
func (t *TodoWrite) Schema() map[string]any {
	return objectSchema(map[string]any{
		"todos": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":      map[string]any{"type": "string"},
					"content": map[string]any{"type": "string"},
					"status":  map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "completed", "cancelled"}},
				},
				"required": []string{"id"},
			},
		},
	}, []string{"todos"})
}

func (t *TodoWrite) Exec(ctx context.Context, args json.RawMessage) Result {
	var body struct {
		Todos []Todo `json:"todos"`
	}
	if err := json.Unmarshal(args, &body); err != nil {
		return Result{Error: fmt.Errorf("invalid todos: %w", err)}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	byID := map[string]int{}
	for i, it := range t.items {
		byID[it.ID] = i
	}
	for _, todo := range body.Todos {
		if todo.ID == "" {
			continue
		}
		if todo.Status == "" {
			todo.Status = TodoPending
		}
		if i, ok := byID[todo.ID]; ok {
			if todo.Content != "" {
				t.items[i].Content = todo.Content
			}
			t.items[i].Status = todo.Status
			continue
		}
		t.items = append(t.items, todo)
		byID[todo.ID] = len(t.items) - 1
	}
	return Result{Content: t.renderLocked()}
}

func (t *TodoWrite) Snapshot() []Todo {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Todo, len(t.items))
	copy(out, t.items)
	return out
}

func (t *TodoWrite) renderLocked() string {
	if len(t.items) == 0 {
		return "(no todos)"
	}
	var b strings.Builder
	for _, it := range t.items {
		mark := "[ ]"
		switch it.Status {
		case TodoInProgress:
			mark = "[~]"
		case TodoCompleted:
			mark = "[x]"
		case TodoCancelled:
			mark = "[-]"
		}
		fmt.Fprintf(&b, "%s %s %s\n", mark, it.ID, it.Content)
	}
	return b.String()
}
