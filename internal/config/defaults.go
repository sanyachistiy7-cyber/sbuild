package config

import (
	"os"
	"path/filepath"
	"runtime"
)

func Defaults() Config {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	if cwd == "" {
		cwd, _ = os.UserHomeDir()
	}
	temp := 0.7
	return Config{
		Home:  filepath.Join(home, ".sbuild"),
		CWD:   cwd,
		Model: DefaultModelID,
		Models: ModelsSection{
			Default:         DefaultModelID,
			Temperature:     &temp,
			MaxRetries:      DefaultMaxRetries,
			IdleTimeoutSecs: DefaultIdleTimeoutSecs,
		},
		UI: UIConfig{ShowThinking: true, Theme: "night"},
		Session: SessionConfig{
			AutoCompactPercent: DefaultCompactPercent,
			MaxSteps:           DefaultMaxSteps,
		},
		Tools: ToolsConfig{
			ReadMaxBytes:     DefaultReadMaxBytes,
			ShellMaxBytes:    DefaultShellMaxBytes,
			ShellTimeoutSecs: DefaultShellTimeoutSecs,
			WebProvider:      "duckduckgo",
			FetchMaxBytes:    80 << 10,
		},
		MCP:        MCPConfig{MaxOutputBytes: 20000},
		MCPServers: map[string]MCPServer{},
		Memory:     MemoryConfig{Enabled: true},
		Subagents:  SubagentsConfig{Enabled: true},
		Sandbox:    SandboxConfig{Profile: "off"},
		ModelDefs: map[string]ModelDef{
			DefaultModelID: {
				Model:           "grok-4.5",
				BaseURL:         DefaultXAIBaseURL,
				Name:            "Grok 4.5",
				Description:     "SpaceXAI default coding model",
				EnvKey:          []string{"XAI_API_KEY"},
				APIBackend:      APIBackendChatCompletions,
				ContextWindow:   131072,
				SpaceXAIDefault: true,
			},
		},
	}
}

func DefaultShell() (name string, argsPrefix []string) {
	if runtime.GOOS == "windows" {
		return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command"}
	}
	return "bash", []string{"-lc"}
}
