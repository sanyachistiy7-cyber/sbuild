package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAnthropicStreamTextAndTool(t *testing.T) {
	payload := strings.Join([]string{
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text"}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"read_file"}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a.go\"}"}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n")
	out := make(chan Event, 8)
	if err := parseAnthropicSSE(context.Background(), strings.NewReader(payload), time.Second, out); err != nil {
		t.Fatal(err)
	}
	close(out)
	var text string
	var tools []ToolCall
	for ev := range out {
		if ev.Type == EventTextDelta {
			text += ev.Text
		}
		if ev.Type == EventToolCall {
			tools = append(tools, *ev.ToolCall)
		}
	}
	if text != "Hi" {
		t.Fatalf("text %q", text)
	}
	if len(tools) != 1 || tools[0].Name != "read_file" || tools[0].Arguments != `{"path":"a.go"}` {
		t.Fatalf("tools %+v", tools)
	}
}

func TestAnthropicHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "k" {
			t.Errorf("key")
		}
		b, _ := io.ReadAll(r.Body)
		var body antReq
		if err := json.Unmarshal(b, &body); err != nil {
			t.Error(err)
		}
		if body.System == "" || body.Model != "claude-sonnet-4" {
			t.Errorf("body %+v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	p := NewAnthropic(HTTPConfig{BaseURL: srv.URL, APIKey: "k", MaxRetries: 1, IdleTimeout: time.Second})
	ch, err := p.Stream(context.Background(), Request{
		Model:    "claude-sonnet-4",
		Messages: []Message{{Role: RoleSystem, Content: "sys"}, {Role: RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for ev := range ch {
		if ev.Type == EventError {
			t.Fatal(ev.Err)
		}
		if ev.Type == EventTextDelta {
			got += ev.Text
		}
	}
	if got != "ok" {
		t.Fatalf("got %q", got)
	}
}
