package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestHTTPToolsListAndCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req rpcRequest
		if err := json.Unmarshal(b, &req); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + idJSON(req.ID) + `,"result":{"protocolVersion":"2024-11-05","serverInfo":{"name":"fake"}}}`))
		case "notifications/initialized":
			w.WriteHeader(202)
		case "tools/list":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + idJSON(req.ID) + `,"result":{"tools":[{"name":"ping","description":"ping","inputSchema":{"type":"object","properties":{}}}]}}`))
		case "tools/call":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + idJSON(req.ID) + `,"result":{"content":[{"type":"text","text":"pong"}]}}`))
		default:
			t.Errorf("method %s", req.Method)
		}
	}))
	defer srv.Close()

	cfg := config.Defaults()
	cfg.Home = t.TempDir()
	cfg.MCPServers = map[string]config.MCPServer{
		"fake": {URL: srv.URL, ToolTimeoutSec: 5},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	mgr, ts, err := Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	if len(ts) != 1 || ts[0].Name() != "fake__ping" {
		t.Fatalf("tools %+v", ts)
	}
	res := ts[0].Exec(ctx, []byte(`{}`))
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	if res.Content != "pong" {
		t.Fatalf("content %q", res.Content)
	}
}

func idJSON(id any) string {
	b, _ := json.Marshal(id)
	return string(b)
}
