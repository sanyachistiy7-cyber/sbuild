package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPrecedenceFlagOverEnvOverProjectOverUser(t *testing.T) {
	home := t.TempDir()
	userDir := filepath.Join(home, "user")
	proj := filepath.Join(home, "proj")
	if err := os.MkdirAll(filepath.Join(userDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".sbuild"), 0o755); err != nil {
		t.Fatal(err)
	}
	userTOML := `
[models]
default = "from-user"
[model.from-user]
model = "user-id"
base_url = "https://user.example/v1"
[model.from-project]
model = "should-be-overridden"
base_url = "https://user-project.example/v1"
[model.from-flag]
model = "flag-id"
base_url = "https://flag.example/v1"
`
	projTOML := `
[models]
default = "from-project"
[model.from-project]
model = "project-id"
base_url = "https://project.example/v1"
temperature = 0.2
`
	if err := os.WriteFile(filepath.Join(userDir, "config.toml"), []byte(userTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".sbuild", "config.toml"), []byte(projTOML), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SBUILD_HOME", userDir)
	t.Setenv("SBUILD_MODEL", "from-project")
	t.Setenv("SBUILD_YOLO", "true")

	cfg, err := Load(Flags{
		CWD:     proj,
		Model:   "from-flag",
		Yolo:    false,
		YoloSet: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "from-flag" {
		t.Fatalf("model: got %q want from-flag", cfg.Model)
	}
	if cfg.Yolo {
		t.Fatal("flag yolo=false should beat env true")
	}
	def, ok := cfg.ModelDefs["from-project"]
	if !ok {
		t.Fatal("missing from-project model")
	}
	if def.Model != "project-id" {
		t.Fatalf("project overlay model id: %q", def.Model)
	}
	if def.BaseURL != "https://project.example/v1" {
		t.Fatalf("project overlay url: %q", def.BaseURL)
	}
	if def.Temperature == nil || *def.Temperature != 0.2 {
		t.Fatalf("project temperature: %+v", def.Temperature)
	}
}

func TestEnvKeyStringOrArray(t *testing.T) {
	home := t.TempDir()
	tomlSrc := `
[model.a]
model = "a"
base_url = "https://a.example/v1"
env_key = "AAA_KEY"

[model.b]
model = "b"
base_url = "https://b.example/v1"
env_key = ["BBB_KEY", "BBB_ALT"]
`
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(tomlSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SBUILD_HOME", home)
	t.Setenv("AAA_KEY", "aaa")
	t.Setenv("BBB_ALT", "bbb")
	cfg, err := Load(Flags{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.ModelDefs["a"]
	if got := cfg.ResolveAPIKey(a); got != "aaa" {
		t.Fatalf("a key: %q", got)
	}
	b := cfg.ModelDefs["b"]
	if got := cfg.ResolveAPIKey(b); got != "bbb" {
		t.Fatalf("b key: %q", got)
	}
}

func TestSelectedModelUnknown(t *testing.T) {
	cfg := Defaults()
	cfg.Model = "nope"
	if _, err := cfg.SelectedModel(); err == nil {
		t.Fatal("expected error")
	}
}

func TestMCPAndThemeOverlay(t *testing.T) {
	home := t.TempDir()
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".sbuild"), 0o755); err != nil {
		t.Fatal(err)
	}
	user := `
[ui]
theme = "tokyo"
[mcp]
max_output_bytes = 1234
[mcp_servers.github]
command = "npx"
args = ["-y", "github"]
enabled = true
`
	project := `
[mcp_servers.github]
args = ["-y", "github", "--extra"]
[mcp_servers.remote]
url = "https://mcp.example/mcp"
`
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".sbuild", "config.toml"), []byte(project), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SBUILD_HOME", home)
	cfg, err := Load(Flags{CWD: proj})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.Theme != "tokyo" {
		t.Fatalf("theme %q", cfg.UI.Theme)
	}
	if cfg.MCP.MaxOutputBytes != 1234 {
		t.Fatalf("mcp bytes %d", cfg.MCP.MaxOutputBytes)
	}
	gh := cfg.MCPServers["github"]
	if len(gh.Args) != 3 || gh.Args[2] != "--extra" {
		t.Fatalf("github args %+v", gh.Args)
	}
	if cfg.MCPServers["remote"].URL != "https://mcp.example/mcp" {
		t.Fatalf("remote %+v", cfg.MCPServers["remote"])
	}
}

func TestSpaceXAIKeyFallback(t *testing.T) {
	cfg := Defaults()
	t.Setenv("XAI_API_KEY", "xai-test")
	def, err := cfg.SelectedModel()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ResolveAPIKey(def); got != "xai-test" {
		t.Fatalf("key: %q", got)
	}
}
