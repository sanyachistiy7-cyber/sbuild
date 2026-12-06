package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// Flags are CLI overrides applied last.
type Flags struct {
	Home     string
	CWD      string
	Model    string
	Yolo     bool
	YoloSet  bool
	Prompt   string
	Continue bool
	Resume   string
	Sandbox  string
	Worktree string
	Setup    bool
}

type fileConfig struct {
	Models     fileModels            `toml:"models"`
	UI         fileUI                `toml:"ui"`
	Session    fileSession           `toml:"session"`
	Tools      fileTools             `toml:"tools"`
	Features   fileFeatures          `toml:"features"`
	MCP        fileMCP               `toml:"mcp"`
	MCPServers map[string]fileMCPSrv `toml:"mcp_servers"`
	Memory     fileToggle            `toml:"memory"`
	Subagents  fileToggle            `toml:"subagents"`
	Sandbox    fileSandbox           `toml:"sandbox"`
	Compat     fileCompat            `toml:"compat"`
	Model      map[string]fileModel  `toml:"model"`
}

type fileSandbox struct {
	Profile string `toml:"profile"`
}

type fileCompat struct {
	Claude fileVendor `toml:"claude"`
	Cursor fileVendor `toml:"cursor"`
}

type fileVendor struct {
	Skills *bool `toml:"skills"`
}

type fileToggle struct {
	Enabled *bool `toml:"enabled"`
}

type fileModels struct {
	Default         *string           `toml:"default"`
	ExtraHeaders    map[string]string `toml:"extra_headers"`
	Temperature     *float64          `toml:"temperature"`
	TopP            *float64          `toml:"top_p"`
	MaxTokens       *int              `toml:"max_completion_tokens"`
	MaxRetries      *int              `toml:"max_retries"`
	IdleTimeoutSecs *int              `toml:"inference_idle_timeout_secs"`
}

type fileUI struct {
	ShowThinking *bool  `toml:"show_thinking_blocks"`
	Theme        string `toml:"theme"`
}

type fileSession struct {
	AutoCompactPercent *int   `toml:"auto_compact_threshold_percent"`
	MaxSteps           *int   `toml:"max_steps"`
	CompactModel       string `toml:"compact_model"`
}

type fileTools struct {
	RespectGitignore *bool  `toml:"respect_gitignore"`
	ReadMaxBytes     *int   `toml:"read_max_bytes"`
	ShellMaxBytes    *int   `toml:"shell_max_bytes"`
	ShellTimeoutSecs *int   `toml:"shell_timeout_secs"`
	WebProvider      string `toml:"web_provider"`
	FetchMaxBytes    *int   `toml:"fetch_max_bytes"`
}

type fileMCP struct {
	MaxOutputBytes *int `toml:"max_output_bytes"`
}

type fileMCPSrv struct {
	Command           string            `toml:"command"`
	Args              []string          `toml:"args"`
	Env               map[string]string `toml:"env"`
	URL               string            `toml:"url"`
	Headers           map[string]string `toml:"headers"`
	Enabled           *bool             `toml:"enabled"`
	StartupTimeoutSec int               `toml:"startup_timeout_sec"`
	ToolTimeoutSec    int               `toml:"tool_timeout_sec"`
}

type fileFeatures struct {
	Telemetry *bool `toml:"telemetry"`
}

type fileModel struct {
	Model         string            `toml:"model"`
	BaseURL       string            `toml:"base_url"`
	Name          string            `toml:"name"`
	Description   string            `toml:"description"`
	APIKey        string            `toml:"api_key"`
	EnvKey        any               `toml:"env_key"`
	APIBackend    string            `toml:"api_backend"`
	Temperature   *float64          `toml:"temperature"`
	TopP          *float64          `toml:"top_p"`
	MaxTokens     *int              `toml:"max_completion_tokens"`
	ContextWindow int               `toml:"context_window"`
	ExtraHeaders  map[string]string `toml:"extra_headers"`
	QueryParams   map[string]string `toml:"query_params"`
}

// Load resolves config from defaults, user file, project file, env, then flags.
func Load(flags Flags) (Config, error) {
	cfg := Defaults()
	if flags.Home != "" {
		cfg.Home = flags.Home
	}
	if v := strings.TrimSpace(os.Getenv("SBUILD_HOME")); v != "" && flags.Home == "" {
		cfg.Home = expandHome(v)
	}

	userFile := filepath.Join(cfg.Home, "config.toml")
	if err := overlayFile(&cfg, userFile); err != nil {
		return Config{}, err
	}

	cwd := cfg.CWD
	if flags.CWD != "" {
		cwd = flags.CWD
	}
	abs, err := filepath.Abs(cwd)
	if err == nil {
		cwd = abs
	}
	cfg.CWD = cwd

	if err := overlayFile(&cfg, filepath.Join(cfg.CWD, ".sbuild", "config.toml")); err != nil {
		return Config{}, err
	}

	applyEnv(&cfg)
	applyFlags(&cfg, flags)

	if err := os.MkdirAll(cfg.SessionsDir(), 0o755); err != nil {
		return Config{}, fmt.Errorf("create sessions dir: %w", err)
	}
	if err := os.MkdirAll(cfg.LogsDir(), 0o755); err != nil {
		return Config{}, fmt.Errorf("create logs dir: %w", err)
	}
	if err := os.MkdirAll(cfg.SkillsDir(), 0o755); err != nil {
		return Config{}, fmt.Errorf("create skills dir: %w", err)
	}
	if err := os.MkdirAll(cfg.GrantsDir(), 0o755); err != nil {
		return Config{}, fmt.Errorf("create grants dir: %w", err)
	}
	if err := os.MkdirAll(cfg.MemoryDir(), 0o755); err != nil {
		return Config{}, fmt.Errorf("create memory dir: %w", err)
	}
	if err := os.MkdirAll(cfg.HooksDir(), 0o755); err != nil {
		return Config{}, fmt.Errorf("create hooks dir: %w", err)
	}
	if err := os.MkdirAll(cfg.PluginsDir(), 0o755); err != nil {
		return Config{}, fmt.Errorf("create plugins dir: %w", err)
	}
	if err := ensureUserConfig(userFile); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func overlayFile(cfg *Config, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read config %s: %w", path, err)
	}
	var fc fileConfig
	if err := toml.Unmarshal(data, &fc); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	applyFile(cfg, fc)
	return nil
}

func applyFile(cfg *Config, fc fileConfig) {
	if fc.Models.Default != nil && *fc.Models.Default != "" {
		cfg.Models.Default = *fc.Models.Default
		cfg.Model = *fc.Models.Default
	}
	if fc.Models.ExtraHeaders != nil {
		cfg.Models.ExtraHeaders = mergeHeaders(cfg.Models.ExtraHeaders, fc.Models.ExtraHeaders)
	}
	if fc.Models.Temperature != nil {
		cfg.Models.Temperature = fc.Models.Temperature
	}
	if fc.Models.TopP != nil {
		cfg.Models.TopP = fc.Models.TopP
	}
	if fc.Models.MaxTokens != nil {
		cfg.Models.MaxTokens = fc.Models.MaxTokens
	}
	if fc.Models.MaxRetries != nil {
		cfg.Models.MaxRetries = *fc.Models.MaxRetries
	}
	if fc.Models.IdleTimeoutSecs != nil {
		cfg.Models.IdleTimeoutSecs = *fc.Models.IdleTimeoutSecs
	}
	if fc.UI.ShowThinking != nil {
		cfg.UI.ShowThinking = *fc.UI.ShowThinking
	}
	if fc.UI.Theme != "" {
		cfg.UI.Theme = fc.UI.Theme
	}
	if fc.Session.AutoCompactPercent != nil {
		cfg.Session.AutoCompactPercent = *fc.Session.AutoCompactPercent
	}
	if fc.Session.MaxSteps != nil {
		cfg.Session.MaxSteps = *fc.Session.MaxSteps
	}
	if fc.Session.CompactModel != "" {
		cfg.Session.CompactModel = fc.Session.CompactModel
	}
	if fc.Tools.RespectGitignore != nil {
		cfg.Tools.RespectGitignore = *fc.Tools.RespectGitignore
	}
	if fc.Tools.ReadMaxBytes != nil {
		cfg.Tools.ReadMaxBytes = *fc.Tools.ReadMaxBytes
	}
	if fc.Tools.ShellMaxBytes != nil {
		cfg.Tools.ShellMaxBytes = *fc.Tools.ShellMaxBytes
	}
	if fc.Tools.ShellTimeoutSecs != nil {
		cfg.Tools.ShellTimeoutSecs = *fc.Tools.ShellTimeoutSecs
	}
	if fc.Tools.WebProvider != "" {
		cfg.Tools.WebProvider = fc.Tools.WebProvider
	}
	if fc.Tools.FetchMaxBytes != nil {
		cfg.Tools.FetchMaxBytes = *fc.Tools.FetchMaxBytes
	}
	if fc.Features.Telemetry != nil {
		cfg.Features.Telemetry = *fc.Features.Telemetry
	}
	if fc.MCP.MaxOutputBytes != nil {
		cfg.MCP.MaxOutputBytes = *fc.MCP.MaxOutputBytes
	}
	if fc.Memory.Enabled != nil {
		cfg.Memory.Enabled = *fc.Memory.Enabled
	}
	if fc.Subagents.Enabled != nil {
		cfg.Subagents.Enabled = *fc.Subagents.Enabled
	}
	if fc.Sandbox.Profile != "" {
		cfg.Sandbox.Profile = fc.Sandbox.Profile
	}
	if fc.Compat.Claude.Skills != nil {
		cfg.Compat.Claude.Skills = *fc.Compat.Claude.Skills
	}
	if fc.Compat.Cursor.Skills != nil {
		cfg.Compat.Cursor.Skills = *fc.Compat.Cursor.Skills
	}
	for name, srv := range fc.MCPServers {
		if cfg.MCPServers == nil {
			cfg.MCPServers = map[string]MCPServer{}
		}
		existing := cfg.MCPServers[name]
		cfg.MCPServers[name] = overlayMCP(existing, srv)
	}
	for id, fm := range fc.Model {
		existing := cfg.ModelDefs[id]
		merged := overlayModel(existing, fm)
		if cfg.ModelDefs == nil {
			cfg.ModelDefs = map[string]ModelDef{}
		}
		cfg.ModelDefs[id] = merged
	}
}

func overlayModel(base ModelDef, fm fileModel) ModelDef {
	if fm.Model != "" {
		base.Model = fm.Model
	}
	if fm.BaseURL != "" {
		base.BaseURL = strings.TrimRight(fm.BaseURL, "/")
	}
	if fm.Name != "" {
		base.Name = fm.Name
	}
	if fm.Description != "" {
		base.Description = fm.Description
	}
	if fm.APIKey != "" {
		base.APIKey = fm.APIKey
	}
	if keys := parseEnvKey(fm.EnvKey); len(keys) > 0 {
		base.EnvKey = keys
	}
	if fm.APIBackend != "" {
		base.APIBackend = fm.APIBackend
	}
	if fm.Temperature != nil {
		base.Temperature = fm.Temperature
	}
	if fm.TopP != nil {
		base.TopP = fm.TopP
	}
	if fm.MaxTokens != nil {
		base.MaxTokens = fm.MaxTokens
	}
	if fm.ContextWindow > 0 {
		base.ContextWindow = fm.ContextWindow
	}
	if fm.ExtraHeaders != nil {
		base.ExtraHeaders = mergeHeaders(base.ExtraHeaders, fm.ExtraHeaders)
	}
	if fm.QueryParams != nil {
		base.QueryParams = mergeHeaders(base.QueryParams, fm.QueryParams)
	}
	return base
}

func overlayMCP(base MCPServer, f fileMCPSrv) MCPServer {
	if f.Command != "" {
		base.Command = f.Command
	}
	if len(f.Args) > 0 {
		base.Args = append([]string{}, f.Args...)
	}
	if f.Env != nil {
		base.Env = mergeHeaders(base.Env, f.Env)
	}
	if f.URL != "" {
		base.URL = f.URL
	}
	if f.Headers != nil {
		base.Headers = mergeHeaders(base.Headers, f.Headers)
	}
	if f.Enabled != nil {
		base.Enabled = f.Enabled
	}
	if f.StartupTimeoutSec > 0 {
		base.StartupTimeoutSec = f.StartupTimeoutSec
	}
	if f.ToolTimeoutSec > 0 {
		base.ToolTimeoutSec = f.ToolTimeoutSec
	}
	return base
}

func parseEnvKey(v any) []string {
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		return []string{t}
	case []any:
		var out []string
		for _, item := range t {
			s, ok := item.(string)
			if ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func applyEnv(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("SBUILD_MODEL")); v != "" {
		cfg.Model = v
	}
	if yolo, ok := parseBoolEnv("SBUILD_YOLO"); ok {
		cfg.Yolo = yolo
	}
	if v, ok := parseBoolEnv("SBUILD_MEMORY"); ok {
		cfg.Memory.Enabled = v
	}
	if v, ok := parseBoolEnv("SBUILD_SUBAGENTS"); ok {
		cfg.Subagents.Enabled = v
	}
	if v := strings.TrimSpace(os.Getenv("SBUILD_SANDBOX")); v != "" {
		cfg.Sandbox.Profile = v
	}
	if v, ok := parseBoolEnv("SBUILD_CLAUDE_SKILLS"); ok {
		cfg.Compat.Claude.Skills = v
	}
	if v, ok := parseBoolEnv("SBUILD_CURSOR_SKILLS"); ok {
		cfg.Compat.Cursor.Skills = v
	}
}

func applyFlags(cfg *Config, flags Flags) {
	if flags.CWD != "" {
		if abs, err := filepath.Abs(flags.CWD); err == nil {
			cfg.CWD = abs
		} else {
			cfg.CWD = flags.CWD
		}
	}
	if flags.Model != "" {
		cfg.Model = flags.Model
	}
	if flags.YoloSet {
		cfg.Yolo = flags.Yolo
	}
	cfg.Prompt = flags.Prompt
	cfg.Continue = flags.Continue
	cfg.Resume = flags.Resume
	if flags.Sandbox != "" {
		cfg.Sandbox.Profile = flags.Sandbox
	}
	cfg.Worktree = flags.Worktree
}

func parseBoolEnv(name string) (bool, bool) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return false, false
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		switch strings.ToLower(v) {
		case "1", "yes", "y", "on":
			return true, true
		case "0", "no", "n", "off":
			return false, true
		default:
			return false, false
		}
	}
	return b, true
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func ensureUserConfig(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	const stub = `# S Build user config. Uncomment and edit.
# See README for OpenAI, Anthropic, Gemini, OpenRouter, and Ollama examples.

[models]
default = "grok-4.5"

[ui]
theme = "night"

[model.grok-4.5]
model = "grok-4.5"
base_url = "https://api.x.ai/v1"
env_key = "XAI_API_KEY"
api_backend = "chat_completions"
context_window = 131072
name = "Grok 4.5"

# [mcp_servers.example]
# command = "npx"
# args = ["-y", "@modelcontextprotocol/server-filesystem", "."]
`
	return os.WriteFile(path, []byte(stub), 0o644)
}
