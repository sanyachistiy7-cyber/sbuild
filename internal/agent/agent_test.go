package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/hooks"
	"github.com/sanyachistiy7-cyber/sbuild/internal/llm"
	"github.com/sanyachistiy7-cyber/sbuild/internal/permissions"
	"github.com/sanyachistiy7-cyber/sbuild/internal/tools"
)

type scripted struct {
	rounds [][]llm.Event
	i      int
}

func (s *scripted) ID() string { return "scripted" }
func (s *scripted) Stream(ctx context.Context, req llm.Request) (<-chan llm.Event, error) {
	ch := make(chan llm.Event, 16)
	go func() {
		defer close(ch)
		if s.i >= len(s.rounds) {
			ch <- llm.Event{Type: llm.EventTextDelta, Text: "done"}
			ch <- llm.Event{Type: llm.EventDone}
			return
		}
		for _, ev := range s.rounds[s.i] {
			ch <- ev
		}
		s.i++
	}()
	return ch, nil
}

func TestTurnWritesFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"path": "note.txt", "old_string": "old", "new_string": "new"})
	prov := &scripted{rounds: [][]llm.Event{
		{
			{Type: llm.EventToolCall, ToolCall: &llm.ToolCall{ID: "1", Name: "search_replace", Arguments: string(args)}},
			{Type: llm.EventDone},
		},
		{
			{Type: llm.EventTextDelta, Text: "updated note.txt"},
			{Type: llm.EventDone},
		},
	}}
	cfg := config.Defaults()
	cfg.CWD = dir
	cfg.Yolo = true
	a := &Agent{
		Cfg:      cfg,
		Provider: prov,
		Tools:    tools.Default(cfg, nil),
		Gate:     permissions.New(true, permissions.AutoAllow{}),
	}
	if err := a.Run(context.Background(), "fix the note", func(Event) {}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "note.txt"))
	if strings.TrimSpace(string(data)) != "new" {
		t.Fatalf("file %q", data)
	}
}

func TestPlanModeBlocksOtherWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"path": "note.txt", "old_string": "old", "new_string": "new"})
	prov := &scripted{rounds: [][]llm.Event{
		{
			{Type: llm.EventToolCall, ToolCall: &llm.ToolCall{ID: "1", Name: "search_replace", Arguments: string(args)}},
			{Type: llm.EventDone},
		},
		{{Type: llm.EventTextDelta, Text: "blocked"}, {Type: llm.EventDone}},
	}}
	cfg := config.Defaults()
	cfg.CWD = dir
	a := &Agent{
		Cfg:      cfg,
		Provider: prov,
		Tools:    tools.Default(cfg, nil),
		Gate:     permissions.New(true, permissions.AutoAllow{}),
		PlanMode: true,
	}
	if err := a.Run(context.Background(), "edit", func(Event) {}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.TrimSpace(string(data)) != "old" {
		t.Fatalf("plan mode must not edit: %q", data)
	}
}

func TestSpawnSubagent(t *testing.T) {
	args, _ := json.Marshal(map[string]string{"prompt": "research this", "subagent_type": "explore"})
	prov := &scripted{rounds: [][]llm.Event{
		{
			{Type: llm.EventToolCall, ToolCall: &llm.ToolCall{ID: "1", Name: "spawn_subagent", Arguments: string(args)}},
			{Type: llm.EventDone},
		},
		{{Type: llm.EventTextDelta, Text: "child-ok"}, {Type: llm.EventDone}},
		{{Type: llm.EventTextDelta, Text: "parent-ok"}, {Type: llm.EventDone}},
	}}
	cfg := config.Defaults()
	cfg.CWD = t.TempDir()
	cfg.Subagents.Enabled = true
	a := &Agent{
		Cfg:      cfg,
		Provider: prov,
		Tools:    tools.Default(cfg, nil),
		Gate:     permissions.New(true, permissions.AutoAllow{}),
	}
	a.AttachExtraTools()
	var texts []string
	if err := a.Run(context.Background(), "delegate", func(ev Event) {
		if ev.Kind == KindText {
			texts = append(texts, ev.Text)
		}
	}); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(texts, "")
	if !strings.Contains(joined, "parent-ok") {
		t.Fatalf("parent text %q", joined)
	}
}

func TestStopHookContinues(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		_, _ = io.ReadAll(r.Body)
		if n == 1 {
			_, _ = w.Write([]byte(`{"decision":"block","reason":"keep going"}`))
			return
		}
		_, _ = w.Write([]byte(`{"decision":"allow"}`))
	}))
	defer srv.Close()
	hs := &hooks.Set{}
	hs.Add(hooks.Stop, hooks.Handler{Type: "http", URL: srv.URL, Timeout: 5})
	prov := &scripted{rounds: [][]llm.Event{
		{{Type: llm.EventTextDelta, Text: "a"}, {Type: llm.EventDone}},
		{{Type: llm.EventTextDelta, Text: "b"}, {Type: llm.EventDone}},
	}}
	cfg := config.Defaults()
	cfg.CWD = t.TempDir()
	a := &Agent{
		Cfg:      cfg,
		Provider: prov,
		Tools:    tools.Default(cfg, nil),
		Gate:     permissions.New(true, permissions.AutoAllow{}),
		Hooks:    hs,
	}
	if err := a.Run(context.Background(), "hi", func(Event) {}); err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Fatal("stop hook never ran")
	}
	if prov.i != 2 {
		t.Fatalf("rounds %d", prov.i)
	}
}
