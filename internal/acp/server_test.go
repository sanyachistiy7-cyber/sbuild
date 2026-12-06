package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestStdioInitializeAndNewSession(t *testing.T) {
	cfg := config.Defaults()
	cfg.Home = t.TempDir()
	cfg.CWD = t.TempDir()
	cfg.Yolo = true
	in := strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"` + jsonEscape(cfg.CWD) + `"}}`,
	}, "\n") + "\n")
	var out bytes.Buffer
	boot := func(c config.Config) (*Handle, error) {
		return &Handle{ID: "sess-test", CWD: c.CWD, Run: func(ctx context.Context, prompt string, h func(Event)) error { return nil }, Close: func() {}}, nil
	}
	if err := ServeStdio(cfg, boot, in, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("output %q", out.String())
	}
	var init rpcRes
	if err := json.Unmarshal([]byte(lines[0]), &init); err != nil {
		t.Fatal(err)
	}
	if init.Error != nil {
		t.Fatalf("init %+v", init.Error)
	}
	var created rpcRes
	if err := json.Unmarshal([]byte(lines[1]), &created); err != nil {
		t.Fatal(err)
	}
	if created.Error != nil {
		t.Fatalf("new %+v", created.Error)
	}
	raw, _ := json.Marshal(created.Result)
	if !strings.Contains(string(raw), "sessionId") {
		t.Fatalf("result %s", raw)
	}
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}
