package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/tools"
)

type Transport interface {
	Write(ctx context.Context, raw []byte) error
	Read(ctx context.Context) ([]byte, error)
	Close() error
}

type Client struct {
	Name      string
	transport Transport
	nextID    atomic.Int64
	mu        sync.Mutex
	pending   map[int64]chan rpcResponse
	closed    chan struct{}
	timeout   time.Duration
	maxBytes  int
}

func newClient(name string, t Transport, toolTimeout time.Duration, maxBytes int) *Client {
	if toolTimeout <= 0 {
		toolTimeout = 120 * time.Second
	}
	if maxBytes <= 0 {
		maxBytes = 20000
	}
	c := &Client{
		Name:      name,
		transport: t,
		pending:   map[int64]chan rpcResponse{},
		closed:    make(chan struct{}),
		timeout:   toolTimeout,
		maxBytes:  maxBytes,
	}
	go c.readLoop()
	return c
}

func (c *Client) readLoop() {
	ctx := context.Background()
	for {
		select {
		case <-c.closed:
			return
		default:
		}
		raw, err := c.transport.Read(ctx)
		if err != nil {
			c.failAll(err)
			return
		}
		raw = bytesTrim(raw)
		if len(raw) == 0 {
			continue
		}
		var resp rpcResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			continue
		}
		id, ok := asInt64(resp.ID)
		if !ok {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[id]
		if ok {
			delete(c.pending, id)
		}
		c.mu.Unlock()
		if ok {
			ch <- resp
		}
	}
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan rpcResponse, 1)
	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()
	raw, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	if err := c.transport.Write(ctx, raw); err != nil {
		return nil, err
	}
	to := c.timeout
	if deadline, ok := ctx.Deadline(); ok {
		if d := time.Until(deadline); d < to {
			to = d
		}
	}
	timer := time.NewTimer(to)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closed:
		return nil, fmt.Errorf("mcp %s closed", c.Name)
	case <-timer.C:
		return nil, fmt.Errorf("mcp %s timeout on %s", c.Name, method)
	case resp := <-ch:
		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp.Result, nil
	}
}

func (c *Client) notify(ctx context.Context, method string, params any) error {
	raw, err := json.Marshal(rpcRequest{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	return c.transport.Write(ctx, raw)
}

func (c *Client) Initialize(ctx context.Context) error {
	_, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"clientInfo":      map[string]any{"name": "sbuild", "version": "0.2.0"},
	})
	if err != nil {
		return err
	}
	return c.notify(ctx, "notifications/initialized", map[string]any{})
}

func (c *Client) ListTools(ctx context.Context) ([]toolInfo, error) {
	var all []toolInfo
	cursor := ""
	for {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.call(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var res toolsListResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Tools...)
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return all, nil
}

func (c *Client) CallTool(ctx context.Context, name string, args json.RawMessage) (string, error) {
	var argv any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &argv); err != nil {
			argv = map[string]any{}
		}
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": argv})
	if err != nil {
		return "", err
	}
	var res callResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return string(raw), nil
	}
	var b strings.Builder
	for _, part := range res.Content {
		if part.Text != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(part.Text)
		}
	}
	out := b.String()
	if c.maxBytes > 0 && len(out) > c.maxBytes {
		out = out[:c.maxBytes] + "\n...[truncated]"
	}
	if res.IsError {
		return out, fmt.Errorf("mcp tool error")
	}
	if out == "" {
		out = "(empty)"
	}
	return out, nil
}

func (c *Client) Close() error {
	select {
	case <-c.closed:
	default:
		close(c.closed)
	}
	c.failAll(fmt.Errorf("closed"))
	return c.transport.Close()
}

func (c *Client) failAll(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, ch := range c.pending {
		ch <- rpcResponse{Error: &rpcError{Message: err.Error()}}
		delete(c.pending, id)
	}
}

func bytesTrim(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func asInt64(v any) (int64, bool) {
	switch t := v.(type) {
	case float64:
		return int64(t), true
	case int:
		return int64(t), true
	case int64:
		return t, true
	case json.Number:
		n, err := t.Int64()
		return n, err == nil
	default:
		return 0, false
	}
}

type Manager struct {
	clients []*Client
}

func Start(ctx context.Context, cfg config.Config) (*Manager, []tools.Tool, error) {
	m := &Manager{}
	var ts []tools.Tool
	for name, srv := range cfg.MCPServers {
		if !srv.IsEnabled() {
			continue
		}
		cl, err := dial(ctx, name, srv, cfg)
		if err != nil {
			slog.Warn("mcp server skipped", "name", name, "err", err)
			continue
		}
		initCtx, cancel := context.WithTimeout(ctx, startupTimeout(srv))
		err = cl.Initialize(initCtx)
		if err != nil {
			cancel()
			_ = cl.Close()
			slog.Warn("mcp initialize failed", "name", name, "err", err)
			continue
		}
		listed, err := cl.ListTools(initCtx)
		cancel()
		if err != nil {
			_ = cl.Close()
			slog.Warn("mcp tools/list failed", "name", name, "err", err)
			continue
		}
		m.clients = append(m.clients, cl)
		for _, info := range listed {
			ts = append(ts, wrapTool(cl, name, info))
		}
	}
	return m, ts, nil
}

func (m *Manager) Close() {
	if m == nil {
		return
	}
	for _, c := range m.clients {
		_ = c.Close()
	}
}

func dial(ctx context.Context, name string, srv config.MCPServer, cfg config.Config) (*Client, error) {
	timeout := time.Duration(srv.ToolTimeoutSec) * time.Second
	max := cfg.MCP.MaxOutputBytes
	if srv.URL != "" {
		t, err := newHTTPTransport(srv)
		if err != nil {
			return nil, err
		}
		return newClient(name, t, timeout, max), nil
	}
	if srv.Command == "" {
		return nil, fmt.Errorf("mcp %s: need command or url", name)
	}
	t, err := newStdioTransport(ctx, srv)
	if err != nil {
		return nil, err
	}
	return newClient(name, t, timeout, max), nil
}

func startupTimeout(srv config.MCPServer) time.Duration {
	if srv.StartupTimeoutSec > 0 {
		return time.Duration(srv.StartupTimeoutSec) * time.Second
	}
	return 30 * time.Second
}
