package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/sandbox"
)

type ListDir struct {
	CWD     string
	Sandbox *sandbox.Policy
}

func (t *ListDir) Name() string   { return "list_dir" }
func (t *ListDir) ReadOnly() bool { return true }
func (t *ListDir) Description() string {
	return "List files and directories in one folder. Does not recurse."
}
func (t *ListDir) Schema() map[string]any {
	return objectSchema(map[string]any{
		"path": map[string]any{"type": "string", "description": "Directory path. Defaults to the project root."},
	}, nil)
}

func (t *ListDir) Exec(ctx context.Context, args json.RawMessage) Result {
	path := t.CWD
	if p, err := strArg(args, "path"); err == nil && p != "" {
		abs, err := resolvePath(t.CWD, p)
		if err != nil {
			return Result{Error: err}
		}
		path = abs
	}
	if err := t.Sandbox.AllowRead(path); err != nil {
		return Result{Error: err}
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return Result{Error: err}
	}
	sort.Slice(entries, func(i, j int) bool {
		di, dj := entries[i].IsDir(), entries[j].IsDir()
		if di != dj {
			return di
		}
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", relDisplay(t.CWD, path))
	if len(entries) == 0 {
		b.WriteString("(empty)\n")
		return Result{Content: b.String()}
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			fmt.Fprintf(&b, "  %s/\n", name)
			continue
		}
		info, err := e.Info()
		if err != nil {
			fmt.Fprintf(&b, "  %s\n", name)
			continue
		}
		fmt.Fprintf(&b, "  %s  %d\n", name, info.Size())
	}
	return Result{Content: b.String()}
}
