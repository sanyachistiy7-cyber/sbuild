package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveUserModelRoundtrip(t *testing.T) {
	home := t.TempDir()
	def := ModelDef{
		Model:         "claude-sonnet-4-5",
		Name:          "Claude",
		APIBackend:    APIBackendMessages,
		EnvKey:        []string{"ANTHROPIC_API_KEY"},
		APIKey:        "sk-x",
		ContextWindow: 1000,
	}
	if err := SaveUserModel(home, "claude", def); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	s := string(data)
	if !strings.Contains(s, "claude-sonnet-4-5") || !strings.Contains(s, "sk-x") {
		t.Fatalf("%s", s)
	}
	t.Setenv("SBUILD_HOME", home)
	cfg, err := Load(Flags{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Models.Default != "claude" && cfg.Model != "claude" {
		t.Fatalf("default %q model %q", cfg.Models.Default, cfg.Model)
	}
	got := cfg.ModelDefs["claude"]
	if got.Model != "claude-sonnet-4-5" || got.APIKey != "sk-x" {
		t.Fatalf("%+v", got)
	}
}
