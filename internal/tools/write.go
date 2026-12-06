package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sanyachistiy7-cyber/sbuild/internal/sandbox"
)

type WriteFile struct {
	CWD     string
	Sandbox *sandbox.Policy
}

func (t *WriteFile) Name() string   { return "write_file" }
func (t *WriteFile) ReadOnly() bool { return false }
func (t *WriteFile) Description() string {
	return "Create or overwrite a file. Prefer search_replace for existing files when changing a small unique region."
}
func (t *WriteFile) Schema() map[string]any {
	return objectSchema(map[string]any{
		"path":    map[string]any{"type": "string"},
		"content": map[string]any{"type": "string"},
	}, []string{"path", "content"})
}

func (t *WriteFile) Exec(ctx context.Context, args json.RawMessage) Result {
	path, err := strArg(args, "path")
	if err != nil {
		return Result{Error: err}
	}
	content, err := strArg(args, "content")
	if err != nil {
		return Result{Error: err}
	}
	abs, err := resolvePath(t.CWD, path)
	if err != nil {
		return Result{Error: err}
	}
	if err := t.Sandbox.AllowWrite(abs); err != nil {
		return Result{Error: err}
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return Result{Error: err}
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		return Result{Error: err}
	}
	return Result{Content: fmt.Sprintf("wrote %s (%d bytes)", relDisplay(t.CWD, abs), len(content))}
}
