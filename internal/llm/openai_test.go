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

func TestParseSSETextAndToolCall(t *testing.T) {
	payload := strings.Join([]string{
		`data: {"choices":[{"delta":{"content":"Hello"}}]}`,
		``,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"read_file","arguments":"{\"p"}}]}}]}`,
		``,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"ath\":\"x\"}"}}]}}]}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")
	out := make(chan Event, 8)
	err := parseSSE(context.Background(), strings.NewReader(payload), time.Second, out)
	if err != nil {
		t.Fatal(err)
	}
	close(out)
	var texts []string
	var tools []ToolCall
	var done bool
	for ev := range out {
		switch ev.Type {
		case EventTextDelta:
			texts = append(texts, ev.Text)
		case EventToolCall:
			tools = append(tools, *ev.ToolCall)
		case EventDone:
			done = true
		case EventError:
			t.Fatalf("event error: %v", ev.Err)
		}
	}
	if strings.Join(texts, "") != "Hello" {
		t.Fatalf("text: %#v", texts)
	}
	if len(tools) != 1 || tools[0].Name != "read_file" || tools[0].Arguments != `{"path":"x"}` {
		t.Fatalf("tools: %+v", tools)
	}
	if !done {
		t.Fatal("missing done")
	}
}

func TestStreamHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer k" {
			t.Errorf("auth %s", got)
		}
		body, _ := io.ReadAll(r.Body)
		var cr chatRequest
		if err := json.Unmarshal(body, &cr); err != nil {
			t.Error(err)
		}
		if !cr.Stream || cr.Model != "grok-4.5" {
			t.Errorf("body %+v", cr)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	p := NewOpenAI(OpenAIConfig{BaseURL: srv.URL + "/v1", APIKey: "k", MaxRetries: 1, IdleTimeout: time.Second})
	ch, err := p.Stream(context.Background(), Request{Model: "grok-4.5", Messages: []Message{{Role: RoleUser, Content: "hi"}}})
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

func TestRetryOn500(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			w.WriteHeader(500)
			_, _ = io.WriteString(w, "boom")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"r\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	p := NewOpenAI(OpenAIConfig{BaseURL: srv.URL, APIKey: "k", MaxRetries: 3, IdleTimeout: time.Second})
	ch, err := p.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "x"}}})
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
	if got != "r" || n != 2 {
		t.Fatalf("got %q n=%d", got, n)
	}
}
