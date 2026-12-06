package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestNeedsCredentials(t *testing.T) {
	cfg := config.Defaults()
	cfg.ModelDefs["ollama"] = Provider{ID: "ollama", Local: true, BaseURL: "http://127.0.0.1:11434/v1", ModelID: "x", Backend: "chat_completions"}.Def()
	cfg.Model = "ollama"
	if NeedsCredentials(cfg) {
		t.Fatal("local url should not need a cloud key")
	}
	cfg.Model = "grok-4.5"
	t.Setenv("XAI_API_KEY", "")
	os.Unsetenv("XAI_API_KEY")
	if !NeedsCredentials(cfg) {
		t.Fatal("cloud without key should need credentials")
	}
}

func TestApplyWritesConfigAndEnv(t *testing.T) {
	home := t.TempDir()
	cfg := config.Defaults()
	cfg.Home = home
	p, ok := ByID("claude")
	if !ok {
		t.Fatal("missing claude")
	}
	cfg, err := Apply(cfg, p, "sk-test-claude", "claude-sonnet-4-5", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "claude" {
		t.Fatalf("model %s", cfg.Model)
	}
	if os.Getenv("ANTHROPIC_API_KEY") != "sk-test-claude" {
		t.Fatal("env not set")
	}
	data, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "claude-sonnet-4-5") || !strings.Contains(s, "sk-test-claude") {
		t.Fatalf("config %s", s)
	}
}

func TestWizardKeepLast(t *testing.T) {
	home := t.TempDir()
	cfg := config.Defaults()
	cfg.Home = home
	p, _ := ByID("ollama")
	cfg, err := Apply(cfg, p, "", "llama3.1", "")
	if err != nil {
		t.Fatal(err)
	}
	in := strings.NewReader("0\n")
	var out strings.Builder
	got, err := Run(cfg, in, &out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "ollama" {
		t.Fatalf("got %s", got.Model)
	}
}

func TestWizardClaudeWithKey(t *testing.T) {
	cfg := config.Defaults()
	cfg.Home = t.TempDir()
	in := strings.NewReader("4\nsk-from-menu\n")
	var out strings.Builder
	got, err := Run(cfg, in, &out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "claude" {
		t.Fatalf("model %s; menu:\n%s", got.Model, out.String())
	}
	def := got.ModelDefs["claude"]
	if def.APIKey != "sk-from-menu" {
		t.Fatalf("key %q", def.APIKey)
	}
	if !strings.Contains(out.String(), "console.anthropic.com") {
		t.Fatalf("expected key url in:\n%s", out.String())
	}
}
