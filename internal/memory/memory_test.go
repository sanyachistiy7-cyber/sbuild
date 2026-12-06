package memory

import (
	"os"
	"strings"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestWriteSearchPrompt(t *testing.T) {
	cfg := config.Defaults()
	cfg.Home = t.TempDir()
	cfg.CWD = t.TempDir()
	cfg.Memory.Enabled = true
	s := Open(cfg)
	if _, err := s.Write("user", "Prefers Go modules over GOPATH.", "append"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write("project", "This repo uses Bubble Tea for the TUI.", "append"); err != nil {
		t.Fatal(err)
	}
	got := s.Search("bubble tea", 5)
	if !strings.Contains(strings.ToLower(got), "bubble") {
		t.Fatalf("search %q", got)
	}
	block := s.PromptBlock()
	if !strings.Contains(block, "Go modules") || !strings.Contains(block, "Bubble Tea") {
		t.Fatalf("prompt %q", block)
	}
	if _, err := os.Stat(s.UserFile()); err != nil {
		t.Fatal(err)
	}
}
