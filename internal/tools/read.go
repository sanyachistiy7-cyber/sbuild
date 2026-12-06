package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/sandbox"
)

type ReadFile struct {
	CWD      string
	MaxBytes int
	Sandbox  *sandbox.Policy
}

func (t *ReadFile) Name() string   { return "read_file" }
func (t *ReadFile) ReadOnly() bool { return true }
func (t *ReadFile) Description() string {
	return "Read a file from the workspace. Returns line-numbered text. Use offset/limit for large files."
}
func (t *ReadFile) Schema() map[string]any {
	return objectSchema(map[string]any{
		"path":   map[string]any{"type": "string", "description": "Path relative to the project or absolute."},
		"offset": map[string]any{"type": "integer", "description": "1-based start line. Defaults to 1."},
		"limit":  map[string]any{"type": "integer", "description": "Max lines to return. Defaults to all."},
	}, []string{"path"})
}

func (t *ReadFile) Exec(ctx context.Context, args json.RawMessage) Result {
	path, err := strArg(args, "path")
	if err != nil {
		return Result{Error: err}
	}
	abs, err := resolvePath(t.CWD, path)
	if err != nil {
		return Result{Error: err}
	}
	if err := t.Sandbox.AllowRead(abs); err != nil {
		return Result{Error: err}
	}
	max := t.MaxBytes
	if max <= 0 {
		max = 1 << 20
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return Result{Error: err}
	}
	if fi.IsDir() {
		return Result{Error: fmt.Errorf("%s is a directory; use list_dir", relDisplay(t.CWD, abs))}
	}
	if fi.Size() > int64(max) {
		return Result{Error: fmt.Errorf("file larger than %d bytes; read with offset/limit after listing, or raise read_max_bytes", max)}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return Result{Error: err}
	}
	if isProbablyBinary(data) {
		return Result{Error: fmt.Errorf("refusing to read binary file %s", relDisplay(t.CWD, abs))}
	}
	offset := intArg(args, "offset", 1)
	if offset < 1 {
		offset = 1
	}
	limit := intArg(args, "limit", 0)

	sc := bufio.NewScanner(bytes.NewReader(data))
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 1024*1024)
	var b strings.Builder
	line := 0
	written := 0
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return Result{Error: err}
		}
		line++
		if line < offset {
			continue
		}
		if limit > 0 && written >= limit {
			break
		}
		fmt.Fprintf(&b, "%6d|%s\n", line, sc.Text())
		written++
	}
	if err := sc.Err(); err != nil {
		return Result{Error: err}
	}
	if written == 0 {
		return Result{Content: fmt.Sprintf("(empty or offset %d past end of %s, %d lines)", offset, relDisplay(t.CWD, abs), line)}
	}
	return Result{Content: b.String()}
}
