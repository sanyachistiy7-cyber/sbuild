package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGeminiStreamTextAndTool(t *testing.T) {
	payload := strings.Join([]string{
		`data: {"candidates":[{"content":{"parts":[{"text":"Hello"}]}}]}`,
		``,
		`data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"list_dir","args":{"path":"."}}}]}}]}`,
		``,
	}, "\n")
	out := make(chan Event, 8)
	if err := parseGeminiSSE(context.Background(), strings.NewReader(payload), time.Second, out); err != nil {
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
	if text != "Hello" {
		t.Fatalf("text %q", text)
	}
	if len(tools) != 1 || tools[0].Name != "list_dir" {
		t.Fatalf("tools %+v", tools)
	}
}

func TestGeminiHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "streamGenerateContent") {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.URL.Query().Get("key") != "k" {
			t.Errorf("query key")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"g\"}]}}]}\n\n")
	}))
	defer srv.Close()
	p := NewGemini(HTTPConfig{BaseURL: srv.URL, APIKey: "k", MaxRetries: 1, IdleTimeout: time.Second})
	ch, err := p.Stream(context.Background(), Request{
		Model:    "gemini-2.5-flash",
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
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
	if got != "g" {
		t.Fatalf("got %q", got)
	}
}
