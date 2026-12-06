package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"

	"github.com/sanyachistiy7-cyber/sbuild/internal/tools"
)

type wrapped struct {
	client   *Client
	server   string
	info     toolInfo
	fullName string
	readOnly bool
}

func wrapTool(c *Client, server string, info toolInfo) tools.Tool {
	name := sanitizeName(server) + "__" + sanitizeName(info.Name)
	ro := false
	if info.Annotations != nil {
		ro = info.Annotations.ReadOnlyHint
	}
	return &wrapped{client: c, server: server, info: info, fullName: name, readOnly: ro}
}

func (t *wrapped) Name() string   { return t.fullName }
func (t *wrapped) ReadOnly() bool { return t.readOnly }
func (t *wrapped) Description() string {
	d := t.info.Description
	if d == "" {
		d = "MCP tool " + t.info.Name + " from " + t.server
	}
	return d + " (mcp:" + t.server + ")"
}
func (t *wrapped) Schema() map[string]any {
	if t.info.InputSchema != nil {
		return t.info.InputSchema
	}
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

func (t *wrapped) Exec(ctx context.Context, args json.RawMessage) tools.Result {
	out, err := t.client.CallTool(ctx, t.info.Name, args)
	if err != nil {
		return tools.Result{Content: out, Error: err}
	}
	return tools.Result{Content: out}
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('_')
	}
	out := b.String()
	if out == "" {
		return "tool"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}
