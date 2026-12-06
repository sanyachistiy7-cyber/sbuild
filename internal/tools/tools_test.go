package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestReadWriteAndUniqueReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("hello world\nhello moon\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.CWD = dir
	r := Default(cfg, nil)

	got := r.Exec(context.Background(), "read_file", raw(map[string]any{"path": "a.txt"}))
	if got.Error != nil {
		t.Fatal(got.Error)
	}
	if !strings.Contains(got.Content, "hello world") {
		t.Fatalf("read output: %q", got.Content)
	}

	dup := r.Exec(context.Background(), "search_replace", raw(map[string]any{
		"path": "a.txt", "old_string": "hello", "new_string": "hi",
	}))
	if dup.Error == nil {
		t.Fatal("expected uniqueness error")
	}

	ok := r.Exec(context.Background(), "search_replace", raw(map[string]any{
		"path": "a.txt", "old_string": "hello world", "new_string": "hi world",
	}))
	if ok.Error != nil {
		t.Fatal(ok.Error)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "hi world\nhello moon\n" {
		t.Fatalf("file: %q", data)
	}
}

func TestSandboxReadOnlyBlocksWrite(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.CWD = dir
	cfg.Home = t.TempDir()
	cfg.Sandbox.Profile = "read-only"
	r := Default(cfg, nil)
	got := r.Exec(context.Background(), "write_file", raw(map[string]any{"path": "x.txt", "content": "nope"}))
	if got.Error == nil {
		t.Fatal("expected sandbox deny")
	}
}

func TestGrepFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x\nfunc Hello() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &Grep{CWD: dir}
	res := g.walk(context.Background(), "Hello", dir, "*.go", false, 10)
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	if !strings.Contains(res.Content, "Hello") {
		t.Fatalf("grep: %q", res.Content)
	}
}

func TestTodoMerge(t *testing.T) {
	td := &TodoWrite{}
	_ = td.Exec(context.Background(), raw(map[string]any{
		"todos": []map[string]any{{"id": "a", "content": "one", "status": "pending"}},
	}))
	_ = td.Exec(context.Background(), raw(map[string]any{
		"todos": []map[string]any{{"id": "a", "status": "completed"}},
	}))
	items := td.Snapshot()
	if len(items) != 1 || items[0].Status != TodoCompleted || items[0].Content != "one" {
		t.Fatalf("%+v", items)
	}
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
