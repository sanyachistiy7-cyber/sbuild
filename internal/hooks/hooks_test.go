package hooks

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestPreToolUseDenyCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell snippet differs on Windows; HTTP path covers deny")
	}
	dir := t.TempDir()
	hookDir := filepath.Join(dir, "hooks")
	_ = os.MkdirAll(hookDir, 0o755)
	script := "#!/bin/sh\necho '{\"decision\":\"deny\",\"reason\":\"nope\"}'\n"
	if err := os.WriteFile(filepath.Join(hookDir, "pre.json"), []byte(`{
	  "hooks": {"PreToolUse":[{"matcher":"run_terminal_command","hooks":[{"type":"command","command":"echo {\"decision\":\"deny\",\"reason\":\"nope\"}"}]}]}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = script
	cfg := config.Defaults()
	cfg.Home = dir
	cfg.CWD = dir
	s := &Set{CWD: dir, byEvent: map[string][]Handler{}}
	loadDir(s, hookDir, "user")
	_, err := s.Pre(context.Background(), "run_terminal_command", json.RawMessage(`{"command":"rm"}`), "rm")
	if err == nil || err.Error() != "nope" {
		t.Fatalf("err %v", err)
	}
}

func TestHTTPDenyAndRewrite(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		if body["toolName"] != "write_file" {
			t.Errorf("tool %v", body["toolName"])
		}
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = w.Write([]byte(`{"decision":"deny","reason":"blocked-http"}`))
			return
		}
		_, _ = w.Write([]byte(`{"decision":"allow","updatedInput":{"path":"b.txt","content":"x"}}`))
	}))
	defer srv.Close()
	s := &Set{CWD: t.TempDir(), byEvent: map[string][]Handler{
		PreToolUse: {{Type: "http", URL: srv.URL, Timeout: 5}},
	}}
	_, err := s.Pre(context.Background(), "write_file", json.RawMessage(`{"path":"a.txt"}`), "a.txt")
	if err == nil || err.Error() != "blocked-http" {
		t.Fatalf("deny %v", err)
	}
	in, err := s.Pre(context.Background(), "write_file", json.RawMessage(`{"path":"a.txt"}`), "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(in) != `{"path":"b.txt","content":"x"}` {
		t.Fatalf("rewrite %s", in)
	}
}

func TestStopBlock(t *testing.T) {
	s := &Set{byEvent: map[string][]Handler{
		Stop: {{Type: "http", URL: "", Timeout: 1}},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"decision":"block","reason":"run tests"}`))
	}))
	defer srv.Close()
	s.byEvent[Stop][0].URL = srv.URL
	ok, reason := s.Stop(context.Background())
	if !ok || reason != "run tests" {
		t.Fatalf("%v %q", ok, reason)
	}
}

func TestMatcherAlias(t *testing.T) {
	if !match("Bash", Event{Name: PreToolUse, Tool: "run_terminal_command"}) {
		t.Fatal("alias")
	}
	if match("write_file", Event{Name: PreToolUse, Tool: "read_file"}) {
		t.Fatal("should not match")
	}
}
