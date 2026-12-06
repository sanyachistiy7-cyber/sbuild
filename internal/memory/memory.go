package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

type Store struct {
	Root    string
	Project string
	Enabled bool
}

func Open(cfg config.Config) *Store {
	slug := config.ProjectSlug(cfg.CWD)
	s := &Store{
		Root:    cfg.MemoryDir(),
		Project: filepath.Join(cfg.MemoryDir(), "projects", slug),
		Enabled: cfg.Memory.Enabled,
	}
	_ = os.MkdirAll(s.Root, 0o755)
	_ = os.MkdirAll(s.Project, 0o755)
	return s
}

func (s *Store) UserFile() string    { return filepath.Join(s.Root, "MEMORY.md") }
func (s *Store) ProjectFile() string { return filepath.Join(s.Project, "MEMORY.md") }

func (s *Store) PromptBlock() string {
	if s == nil || !s.Enabled {
		return ""
	}
	var b strings.Builder
	if t := readCap(s.UserFile(), 4000); t != "" {
		b.WriteString("User memory:\n")
		b.WriteString(t)
		b.WriteString("\n\n")
	}
	if t := readCap(s.ProjectFile(), 4000); t != "" {
		b.WriteString("Project memory:\n")
		b.WriteString(t)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func (s *Store) Search(query string, limit int) string {
	if s == nil || !s.Enabled {
		return "memory is disabled"
	}
	if limit <= 0 {
		limit = 8
	}
	q := strings.Fields(strings.ToLower(query))
	if len(q) == 0 {
		return "empty query"
	}
	var hits []string
	for _, path := range []string{s.UserFile(), s.ProjectFile()} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		scope := "user"
		if path == s.ProjectFile() {
			scope = "project"
		}
		paras := strings.Split(string(data), "\n\n")
		for _, p := range paras {
			low := strings.ToLower(p)
			ok := true
			for _, w := range q {
				if len(w) < 2 {
					continue
				}
				if !strings.Contains(low, w) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			hits = append(hits, fmt.Sprintf("[%s] %s", scope, collapse(p)))
			if len(hits) >= limit {
				return strings.Join(hits, "\n---\n")
			}
		}
	}
	if len(hits) == 0 {
		return "no memory hits"
	}
	return strings.Join(hits, "\n---\n")
}

func (s *Store) Write(scope, content, mode string) (string, error) {
	if s == nil || !s.Enabled {
		return "", fmt.Errorf("memory is disabled")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("empty content")
	}
	path := s.UserFile()
	if strings.EqualFold(scope, "project") {
		path = s.ProjectFile()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if strings.EqualFold(mode, "replace") {
		if err := os.WriteFile(path, []byte(content+"\n"), 0o644); err != nil {
			return "", err
		}
		return "replaced " + path, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString("\n" + content + "\n"); err != nil {
		return "", err
	}
	return "appended " + path, nil
}

func readCap(path string, max int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(data))
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

func collapse(s string) string {
	var b strings.Builder
	space := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if len(out) > 400 {
		return out[:400] + "…"
	}
	return out
}
