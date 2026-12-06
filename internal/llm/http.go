package llm

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var errSSEStop = errors.New("sse stop")

type HTTPConfig struct {
	BaseURL     string
	APIKey      string
	MaxRetries  int
	IdleTimeout time.Duration
	HTTPClient  *http.Client
}

func (c *HTTPConfig) normalize() {
	if c.MaxRetries <= 0 {
		c.MaxRetries = 8
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = 10 * time.Minute
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: 0}
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
}

type retryError struct {
	status int
	msg    string
}

func (e retryError) Error() string { return e.msg }

func retryable(err error) bool {
	var r retryError
	if ok := asRetry(err, &r); ok {
		return r.status == 429 || r.status >= 500
	}
	return true
}

func asRetry(err error, dest *retryError) bool {
	r, ok := err.(retryError)
	if ok {
		*dest = r
	}
	return ok
}

func httpStatusError(status int, body []byte) error {
	msg := fmt.Sprintf("llm http %d: %s", status, strings.TrimSpace(string(body)))
	return retryError{status: status, msg: msg}
}

func JoinURL(base, path string) string {
	base = strings.TrimRight(base, "/")
	if path == "" {
		return base
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if strings.HasSuffix(base, path) {
		return base
	}
	if strings.HasSuffix(base, "/v1") && strings.HasPrefix(path, "/v1/") {
		return base + strings.TrimPrefix(path, "/v1")
	}
	if strings.HasSuffix(base, "/v1beta") && strings.HasPrefix(path, "/v1beta/") {
		return base + strings.TrimPrefix(path, "/v1beta")
	}
	return base + path
}

// StreamRetry calls once, retrying while no events have been emitted.
func StreamRetry(ctx context.Context, retries int, once func(ctx context.Context, out chan<- Event) error) <-chan Event {
	out := make(chan Event, 16)
	if retries < 1 {
		retries = 1
	}
	go func() {
		defer close(out)
		var lastErr error
		for i := 0; i < retries; i++ {
			if i > 0 {
				delay := time.Duration(1<<min(i, 5)) * 200 * time.Millisecond
				select {
				case <-ctx.Done():
					out <- Event{Type: EventError, Err: ctx.Err()}
					return
				case <-time.After(delay):
				}
			}
			intercept := make(chan Event, 16)
			errCh := make(chan error, 1)
			go func() {
				errCh <- once(ctx, intercept)
				close(intercept)
			}()
			sent := 0
			for ev := range intercept {
				sent++
				out <- ev
			}
			err := <-errCh
			if err == nil {
				return
			}
			lastErr = err
			if ctx.Err() != nil {
				out <- Event{Type: EventError, Err: ctx.Err()}
				return
			}
			if sent > 0 || !retryable(err) {
				out <- Event{Type: EventError, Err: err}
				return
			}
		}
		out <- Event{Type: EventError, Err: fmt.Errorf("after %d retries: %w", retries, lastErr)}
	}()
	return out
}

func Collect(ctx context.Context, p Provider, req Request) (string, []ToolCall, *Usage, error) {
	ch, err := p.Stream(ctx, req)
	if err != nil {
		return "", nil, nil, err
	}
	var text strings.Builder
	var calls []ToolCall
	var usage *Usage
	for ev := range ch {
		switch ev.Type {
		case EventTextDelta:
			text.WriteString(ev.Text)
		case EventToolCall:
			if ev.ToolCall != nil {
				calls = append(calls, *ev.ToolCall)
			}
		case EventUsage:
			usage = ev.Usage
		case EventError:
			if ev.Err != nil {
				return text.String(), calls, usage, ev.Err
			}
		}
	}
	return text.String(), calls, usage, nil
}

func doJSONStream(ctx context.Context, client *http.Client, method, url string, body []byte, headers map[string]string) (*http.Response, error) {
	httpReq, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	for k, v := range headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		_ = resp.Body.Close()
		return nil, httpStatusError(resp.StatusCode, b)
	}
	return resp, nil
}

type sseHandler func(event, data string) error

func readSSE(ctx context.Context, r io.Reader, idle time.Duration, handle sseHandler) error {
	reader := bufio.NewReader(r)
	idleTimer := time.NewTimer(idle)
	defer idleTimer.Stop()

	type lineOrErr struct {
		line string
		err  error
	}
	lines := make(chan lineOrErr, 1)
	go func() {
		for {
			line, err := reader.ReadString('\n')
			lines <- lineOrErr{line: line, err: err}
			if err != nil {
				return
			}
		}
	}()

	var event, data string
	flush := func() error {
		if strings.TrimSpace(data) == "" && event == "" {
			return nil
		}
		err := handle(event, data)
		event, data = "", ""
		return err
	}

	for {
		if !idleTimer.Stop() {
			select {
			case <-idleTimer.C:
			default:
			}
		}
		idleTimer.Reset(idle)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-idleTimer.C:
			return fmt.Errorf("llm idle timeout")
		case le := <-lines:
			if le.err != nil {
				if le.err == io.EOF {
					if err := flush(); err != nil {
						if errors.Is(err, errSSEStop) {
							return nil
						}
						return err
					}
					return nil
				}
				return le.err
			}
			raw := strings.TrimRight(le.line, "\r\n")
			if raw == "" {
				if err := flush(); err != nil {
					return err
				}
				continue
			}
			if strings.HasPrefix(raw, ":") {
				continue
			}
			if strings.HasPrefix(raw, "event:") {
				event = strings.TrimSpace(strings.TrimPrefix(raw, "event:"))
				continue
			}
			if strings.HasPrefix(raw, "data:") {
				piece := strings.TrimSpace(strings.TrimPrefix(raw, "data:"))
				if data != "" {
					data += "\n"
				}
				data += piece
				continue
			}
		}
	}
}
