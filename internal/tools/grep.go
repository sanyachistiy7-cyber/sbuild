package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type Grep struct {
	CWD              string
	RespectGitignore bool
}

func (t *Grep) Name() string   { return "grep" }
func (t *Grep) ReadOnly() bool { return true }
func (t *Grep) Description() string {
	return "Regex search across files. Uses ripgrep when available, otherwise a Go walker. Case-insensitive optional."
}
func (t *Grep) Schema() map[string]any {
	return objectSchema(map[string]any{
		"pattern":    map[string]any{"type": "string", "description": "Regular expression."},
		"path":       map[string]any{"type": "string", "description": "File or directory to search. Defaults to project root."},
		"glob":       map[string]any{"type": "string", "description": "Optional glob filter, e.g. *.go"},
		"i":          map[string]any{"type": "boolean", "description": "Case-insensitive."},
		"head_limit": map[string]any{"type": "integer", "description": "Max matching lines. Default 200."},
	}, []string{"pattern"})
}

func (t *Grep) Exec(ctx context.Context, args json.RawMessage) Result {
	pattern, err := strArg(args, "pattern")
	if err != nil {
		return Result{Error: err}
	}
	root := t.CWD
	if p, err := strArg(args, "path"); err == nil && p != "" {
		abs, err := resolvePath(t.CWD, p)
		if err != nil {
			return Result{Error: err}
		}
		root = abs
	}
	glob, _ := strArg(args, "glob")
	insensitive := boolArg(args, "i", false)
	limit := intArg(args, "head_limit", 200)
	if limit <= 0 {
		limit = 200
	}
	if _, err := exec.LookPath("rg"); err == nil {
		return t.ripgrep(ctx, pattern, root, glob, insensitive, limit)
	}
	return t.walk(ctx, pattern, root, glob, insensitive, limit)
}

func (t *Grep) ripgrep(ctx context.Context, pattern, root, glob string, insensitive bool, limit int) Result {
	args := []string{"--line-number", "--color", "never", "--max-count", fmt.Sprintf("%d", limit)}
	if insensitive {
		args = append(args, "-i")
	}
	if glob != "" {
		args = append(args, "--glob", glob)
	}
	if t.RespectGitignore {
		args = append(args, "--glob", "!.git")
	} else {
		args = append(args, "-u")
	}
	args = append(args, "--", pattern, root)
	cmd := exec.CommandContext(ctx, "rg", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil && stdout.Len() == 0 {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return Result{Content: "no matches"}
		}
		if stderr.Len() > 0 {
			return Result{Error: fmt.Errorf("rg: %s", strings.TrimSpace(stderr.String()))}
		}
		return Result{Error: err}
	}
	out := stdout.String()
	if strings.TrimSpace(out) == "" {
		return Result{Content: "no matches"}
	}
	return Result{Content: clipLines(out, limit)}
}

func (t *Grep) walk(ctx context.Context, pattern, root, glob string, insensitive bool, limit int) Result {
	if insensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return Result{Error: fmt.Errorf("invalid regex: %w", err)}
	}
	var b strings.Builder
	n := 0
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "vendor" || name == ".sbuild" {
				return filepath.SkipDir
			}
			return nil
		}
		if glob != "" {
			ok, _ := filepath.Match(glob, name)
			if !ok {
				return nil
			}
		}
		data, err := os.ReadFile(path)
		if err != nil || isProbablyBinary(data) {
			return nil
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		line := 0
		for sc.Scan() {
			line++
			if re.MatchString(sc.Text()) {
				fmt.Fprintf(&b, "%s:%d:%s\n", relDisplay(t.CWD, path), line, sc.Text())
				n++
				if n >= limit {
					return errLimit
				}
			}
		}
		return nil
	})
	if err != nil && err != errLimit {
		return Result{Error: err}
	}
	if n == 0 {
		return Result{Content: "no matches"}
	}
	return Result{Content: b.String()}
}

var errLimit = fmt.Errorf("limit")

func clipLines(s string, limit int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= limit {
		return s
	}
	return strings.Join(lines[:limit], "\n") + "\n"
}
