package mcp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

type httpTransport struct {
	url     string
	headers map[string]string
	client  *http.Client
	session string
	mu      sync.Mutex
	inbox   chan []byte
	done    chan struct{}
}

func newHTTPTransport(srv config.MCPServer) (*httpTransport, error) {
	t := &httpTransport{
		url:     srv.URL,
		headers: srv.Headers,
		client:  &http.Client{},
		inbox:   make(chan []byte, 8),
		done:    make(chan struct{}),
	}
	return t, nil
}

func (t *httpTransport) Write(ctx context.Context, raw []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	t.mu.Lock()
	if t.session != "" {
		req.Header.Set("Mcp-Session-Id", t.session)
	}
	t.mu.Unlock()
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		t.mu.Lock()
		t.session = sid
		t.mu.Unlock()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("mcp http %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	ct := resp.Header.Get("Content-Type")
	if strings.Contains(ct, "text/event-stream") {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data != "" && data != "[DONE]" {
				t.push(data)
			}
		}
		return sc.Err()
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	t.push(string(bytes.TrimSpace(b)))
	return nil
}

func (t *httpTransport) push(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	t.inbox <- []byte(s)
}

func (t *httpTransport) Read(ctx context.Context) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-t.done:
		return nil, io.EOF
	case b := <-t.inbox:
		return b, nil
	}
}

func (t *httpTransport) Close() error {
	select {
	case <-t.done:
	default:
		close(t.done)
	}
	return nil
}
