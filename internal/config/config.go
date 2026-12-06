package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	APIBackendChatCompletions = "chat_completions"
	APIBackendMessages        = "messages"
	APIBackendGemini          = "gemini"
	DefaultModelID            = "grok-4.5"
	DefaultXAIBaseURL         = "https://api.x.ai/v1"
	DefaultContextWindow      = 131072
	DefaultMaxRetries         = 8
	DefaultIdleTimeoutSecs    = 600
	DefaultReadMaxBytes       = 1 << 20
	DefaultShellMaxBytes      = 200 << 10
	DefaultShellTimeoutSecs   = 120
	DefaultCompactPercent     = 85
	DefaultMaxSteps           = 40
)

// Config is the fully resolved runtime configuration.
type Config struct {
	Home     string
	CWD      string
	Yolo     bool
	Prompt   string
	Continue bool
	Resume   string
	Model    string
	Worktree string

	Models     ModelsSection
	UI         UIConfig
	Session    SessionConfig
	Tools      ToolsConfig
	Features   FeaturesConfig
	MCP        MCPConfig
	MCPServers map[string]MCPServer
	Memory     MemoryConfig
	Subagents  SubagentsConfig
	Sandbox    SandboxConfig
	Compat     CompatConfig
	PluginDirs []string
	ModelDefs  map[string]ModelDef
}

type ModelsSection struct {
	Default         string
	ExtraHeaders    map[string]string
	Temperature     *float64
	TopP            *float64
	MaxTokens       *int
	MaxRetries      int
	IdleTimeoutSecs int
}

type ModelDef struct {
	Model           string
	BaseURL         string
	Name            string
	Description     string
	APIKey          string
	EnvKey          []string
	APIBackend      string
	Temperature     *float64
	TopP            *float64
	MaxTokens       *int
	ContextWindow   int
	ExtraHeaders    map[string]string
	QueryParams     map[string]string
	SpaceXAIDefault bool
}

type UIConfig struct {
	ShowThinking bool
	Theme        string
}

type SessionConfig struct {
	AutoCompactPercent int
	MaxSteps           int
	CompactModel       string
}

type ToolsConfig struct {
	RespectGitignore bool
	ReadMaxBytes     int
	ShellMaxBytes    int
	ShellTimeoutSecs int
	WebProvider      string
	FetchMaxBytes    int
}

type MCPConfig struct {
	MaxOutputBytes int
}

type MCPServer struct {
	Command           string
	Args              []string
	Env               map[string]string
	URL               string
	Headers           map[string]string
	Enabled           *bool
	StartupTimeoutSec int
	ToolTimeoutSec    int
}

func (s MCPServer) IsEnabled() bool {
	return s.Enabled == nil || *s.Enabled
}

type FeaturesConfig struct {
	Telemetry bool
}

type MemoryConfig struct {
	Enabled bool
}

type SubagentsConfig struct {
	Enabled bool
}

type SandboxConfig struct {
	Profile string
}

type CompatConfig struct {
	Claude CompatVendor
	Cursor CompatVendor
}

type CompatVendor struct {
	Skills bool
}

// SelectedModel returns the model definition for the active model id.
func (c Config) SelectedModel() (ModelDef, error) {
	id := c.Model
	if id == "" {
		id = c.Models.Default
	}
	if id == "" {
		id = DefaultModelID
	}
	def, ok := c.ModelDefs[id]
	if !ok {
		keys := make([]string, 0, len(c.ModelDefs))
		for k := range c.ModelDefs {
			keys = append(keys, k)
		}
		return ModelDef{}, fmt.Errorf("unknown model %q (configured: %s)", id, strings.Join(keys, ", "))
	}
	if def.Model == "" {
		def.Model = id
	}
	if def.APIBackend == "" {
		def.APIBackend = APIBackendChatCompletions
	}
	if def.ContextWindow <= 0 {
		def.ContextWindow = DefaultContextWindow
	}
	if def.BaseURL == "" && def.SpaceXAIDefault {
		def.BaseURL = DefaultXAIBaseURL
	}
	if def.BaseURL == "" {
		switch def.APIBackend {
		case APIBackendMessages, "anthropic", "claude":
			def.BaseURL = "https://api.anthropic.com"
		case APIBackendGemini, "google":
			def.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
		}
	}
	if def.BaseURL == "" {
		return ModelDef{}, fmt.Errorf("model %q has no base_url", id)
	}
	if def.Temperature == nil {
		def.Temperature = c.Models.Temperature
	}
	if def.TopP == nil {
		def.TopP = c.Models.TopP
	}
	if def.MaxTokens == nil {
		def.MaxTokens = c.Models.MaxTokens
	}
	def.ExtraHeaders = mergeHeaders(c.Models.ExtraHeaders, def.ExtraHeaders)
	return def, nil
}

// ResolveAPIKey returns the API key for a model definition.
func (c Config) ResolveAPIKey(def ModelDef) string {
	if strings.TrimSpace(def.APIKey) != "" {
		return def.APIKey
	}
	for _, name := range def.EnvKey {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v
		}
	}
	if def.SpaceXAIDefault {
		if v := strings.TrimSpace(os.Getenv("XAI_API_KEY")); v != "" {
			return v
		}
	}
	return ""
}

func (c Config) SessionsDir() string { return filepath.Join(c.Home, "sessions") }
func (c Config) LogsDir() string     { return filepath.Join(c.Home, "logs") }
func (c Config) SkillsDir() string   { return filepath.Join(c.Home, "skills") }
func (c Config) GrantsDir() string   { return filepath.Join(c.Home, "grants") }
func (c Config) ThemesDir() string   { return filepath.Join(c.Home, "themes") }
func (c Config) MemoryDir() string   { return filepath.Join(c.Home, "memory") }
func (c Config) HooksDir() string    { return filepath.Join(c.Home, "hooks") }
func (c Config) PluginsDir() string  { return filepath.Join(c.Home, "plugins") }

func (c Config) GrantsFile() string {
	return filepath.Join(c.GrantsDir(), ProjectSlug(c.CWD)+".json")
}

func ProjectSlug(cwd string) string {
	return sha256Sum(filepath.Clean(cwd))
}

func sha256Sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

func mergeHeaders(global, local map[string]string) map[string]string {
	if len(global) == 0 && len(local) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range global {
		out[k] = v
	}
	for k, v := range local {
		out[k] = v
	}
	return out
}
