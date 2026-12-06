package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/sandbox"
)

type Shell struct {
	CWD      string
	MaxBytes int
	Timeout  time.Duration
	Sandbox  *sandbox.Policy
}

func (t *Shell) Name() string   { return "run_terminal_command" }
func (t *Shell) ReadOnly() bool { return false }
func (t *Shell) Description() string {
	return "Run a shell command in the project directory. On Windows the shell is PowerShell. Capture stdout/stderr. Prefer dedicated file tools for reads and edits."
}
func (t *Shell) Schema() map[string]any {
	return objectSchema(map[string]any{
		"command":    map[string]any{"type": "string"},
		"timeout_ms": map[string]any{"type": "integer", "description": "Timeout in milliseconds. Default from config."},
	}, []string{"command"})
}

func (t *Shell) Exec(ctx context.Context, args json.RawMessage) Result {
	command, err := strArg(args, "command")
	if err != nil {
		return Result{Error: err}
	}
	timeout := t.Timeout
	if ms := intArg(args, "timeout_ms", 0); ms > 0 {
		timeout = time.Duration(ms) * time.Millisecond
	}
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	if t.Sandbox.ShellBlocked() {
		return Result{Error: fmt.Errorf("sandbox %s: shell is blocked (userspace policy; Windows has no kernel sandbox)", t.Sandbox.Profile)}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	name, prefix := config.DefaultShell()
	argv := append(append([]string{}, prefix...), command)
	name, argv = t.Sandbox.Wrap(name, argv, t.CWD)
	cmd := exec.CommandContext(ctx, name, argv...)
	cmd.Dir = t.CWD
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitWriter{n: t.maxBytes(), buf: &stdout}
	cmd.Stderr = &limitWriter{n: t.maxBytes(), buf: &stderr}
	err = cmd.Run()
	out := strings.TrimRight(stdout.String(), "\n")
	errOut := strings.TrimRight(stderr.String(), "\n")
	var b strings.Builder
	if out != "" {
		b.WriteString(out)
	}
	if errOut != "" {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("stderr:\n")
		b.WriteString(errOut)
	}
	if ctx.Err() == context.DeadlineExceeded {
		return Result{Content: b.String(), Error: fmt.Errorf("timed out after %s", timeout)}
	}
	if err != nil {
		if b.Len() == 0 {
			return Result{Error: err}
		}
		return Result{Content: b.String() + "\n" + err.Error()}
	}
	if b.Len() == 0 {
		return Result{Content: "(no output)"}
	}
	return Result{Content: b.String()}
}

func (t *Shell) maxBytes() int {
	if t.MaxBytes <= 0 {
		return 200 << 10
	}
	return t.MaxBytes
}

type limitWriter struct {
	n   int
	buf *bytes.Buffer
}

func (w *limitWriter) Write(p []byte) (int, error) {
	remain := w.n - w.buf.Len()
	if remain <= 0 {
		return len(p), nil
	}
	if len(p) > remain {
		_, _ = w.buf.Write(p[:remain])
		_, _ = w.buf.WriteString("\n...[truncated]")
		return len(p), nil
	}
	return w.buf.Write(p)
}
