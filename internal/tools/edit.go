package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/sandbox"
)

type SearchReplace struct {
	CWD     string
	Sandbox *sandbox.Policy
}

func (t *SearchReplace) Name() string   { return "search_replace" }
func (t *SearchReplace) ReadOnly() bool { return false }
func (t *SearchReplace) Description() string {
	return "Replace an exact unique substring in a file. old_string must match exactly once unless replace_all is true. new_string must differ from old_string."
}
func (t *SearchReplace) Schema() map[string]any {
	return objectSchema(map[string]any{
		"path":        map[string]any{"type": "string"},
		"old_string":  map[string]any{"type": "string"},
		"new_string":  map[string]any{"type": "string"},
		"replace_all": map[string]any{"type": "boolean", "description": "Replace every occurrence. Default false."},
	}, []string{"path", "old_string", "new_string"})
}

func (t *SearchReplace) Exec(ctx context.Context, args json.RawMessage) Result {
	path, err := strArg(args, "path")
	if err != nil {
		return Result{Error: err}
	}
	oldS, err := strArg(args, "old_string")
	if err != nil {
		return Result{Error: err}
	}
	newS, err := strArg(args, "new_string")
	if err != nil {
		return Result{Error: err}
	}
	if oldS == newS {
		return Result{Error: fmt.Errorf("new_string must differ from old_string")}
	}
	replaceAll := boolArg(args, "replace_all", false)
	abs, err := resolvePath(t.CWD, path)
	if err != nil {
		return Result{Error: err}
	}
	if err := t.Sandbox.AllowWrite(abs); err != nil {
		return Result{Error: err}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return Result{Error: err}
	}
	src := string(data)
	n := strings.Count(src, oldS)
	if n == 0 {
		return Result{Error: fmt.Errorf("old_string not found in %s", relDisplay(t.CWD, abs))}
	}
	if n > 1 && !replaceAll {
		return Result{Error: fmt.Errorf("old_string matched %d times in %s; pass replace_all=true or add more context to make it unique", n, relDisplay(t.CWD, abs))}
	}
	var out string
	if replaceAll {
		out = strings.ReplaceAll(src, oldS, newS)
	} else {
		out = strings.Replace(src, oldS, newS, 1)
		n = 1
	}
	if err := os.WriteFile(abs, []byte(out), 0o644); err != nil {
		return Result{Error: err}
	}
	return Result{Content: fmt.Sprintf("updated %s (%d replacement(s))", relDisplay(t.CWD, abs), n)}
}
