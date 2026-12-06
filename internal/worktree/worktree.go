package worktree

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func Available(dir string) bool {
	if _, err := exec.LookPath("git"); err != nil {
		return false
	}
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

func Root(dir string) (string, error) {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("not a git work tree: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func Add(repo, name string) (path string, cleanup func() error, err error) {
	root, err := Root(repo)
	if err != nil {
		return "", nil, err
	}
	if name == "" {
		name = "wt-" + shortID()
	}
	name = sanitize(name)
	path = filepath.Join(root, ".sbuild", "worktrees", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(path); err == nil {
		return "", nil, fmt.Errorf("worktree path exists: %s", path)
	}
	branch := "sbuild/" + name
	cmd := exec.Command("git", "-C", root, "worktree", "add", "-B", branch, path, "HEAD")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", nil, fmt.Errorf("git worktree add: %v: %s", err, strings.TrimSpace(string(out)))
	}
	cleanup = func() error {
		c := exec.Command("git", "-C", root, "worktree", "remove", "--force", path)
		_, _ = c.CombinedOutput()
		_ = os.RemoveAll(path)
		return nil
	}
	return path, cleanup, nil
}

func shortID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func sanitize(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "wt"
	}
	return out
}
