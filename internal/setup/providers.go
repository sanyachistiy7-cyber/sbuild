package setup

import (
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

type Provider struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Hint    string   `json:"hint"`
	KeyURL  string   `json:"key_url"`
	Local   bool     `json:"local"`
	Group   string   `json:"group"`
	ModelID string   `json:"model_id"`
	BaseURL string   `json:"base_url"`
	Backend string   `json:"backend"`
	EnvKey  []string `json:"env_key"`
	Context int      `json:"context"`
}

func Providers() []Provider {
	return []Provider{
		{
			ID: "ollama", Title: "Ollama (на этом компьютере)", Hint: "локально, без облачного ключа",
			Local: true, Group: "pc", ModelID: "llama3.1", BaseURL: "http://127.0.0.1:11434/v1",
			Backend: config.APIBackendChatCompletions, Context: 32768,
		},
		{
			ID: "lmstudio", Title: "LM Studio (на этом компьютере)", Hint: "локально, порт 1234",
			Local: true, Group: "pc", ModelID: "local-model", BaseURL: "http://127.0.0.1:1234/v1",
			Backend: config.APIBackendChatCompletions, Context: 32768,
		},
		{
			ID: "grok-4.5", Title: "Grok / SpaceXAI", Hint: "сайт grok.com, ключ с console.x.ai", Group: "web",
			KeyURL: "https://console.x.ai", ModelID: "grok-4.5", BaseURL: config.DefaultXAIBaseURL,
			Backend: config.APIBackendChatCompletions, EnvKey: []string{"XAI_API_KEY"}, Context: 131072,
		},
		{
			ID: "claude", Title: "Claude (Anthropic)", Hint: "сайт claude.ai, ключ с console.anthropic.com", Group: "web",
			KeyURL: "https://console.anthropic.com", ModelID: "claude-sonnet-4-5",
			Backend: config.APIBackendMessages, EnvKey: []string{"ANTHROPIC_API_KEY"}, Context: 200000,
		},
		{
			ID: "openai", Title: "ChatGPT / OpenAI", Hint: "сайт chatgpt.com, ключ с platform.openai.com", Group: "web",
			KeyURL: "https://platform.openai.com/api-keys", ModelID: "gpt-4.1",
			BaseURL: "https://api.openai.com/v1", Backend: config.APIBackendChatCompletions,
			EnvKey: []string{"OPENAI_API_KEY"}, Context: 128000,
		},
		{
			ID: "gemini", Title: "Gemini (Google)", Hint: "ключ с aistudio.google.com", Group: "web",
			KeyURL: "https://aistudio.google.com/apikey", ModelID: "gemini-2.5-flash",
			Backend: config.APIBackendGemini, EnvKey: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}, Context: 1000000,
		},
		{
			ID: "openrouter", Title: "OpenRouter", Hint: "много моделей через один ключ", Group: "web",
			KeyURL: "https://openrouter.ai/keys", ModelID: "anthropic/claude-sonnet-4",
			BaseURL: "https://openrouter.ai/api/v1", Backend: config.APIBackendChatCompletions,
			EnvKey: []string{"OPENROUTER_API_KEY"}, Context: 128000,
		},
		{
			ID: "custom", Title: "Свой сервер (OpenAI-compatible)", Hint: "любой URL /v1", Group: "web",
			ModelID: "my-model", BaseURL: "http://127.0.0.1:8000/v1",
			Backend: config.APIBackendChatCompletions, Context: 32768,
		},
	}
}

func ByID(id string) (Provider, bool) {
	for _, p := range Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (p Provider) Def() config.ModelDef {
	d := config.ModelDef{
		Model:         p.ModelID,
		BaseURL:       p.BaseURL,
		Name:          p.Title,
		Description:   p.Hint,
		EnvKey:        p.EnvKey,
		APIBackend:    p.Backend,
		ContextWindow: p.Context,
	}
	if p.ID == "grok-4.5" {
		d.SpaceXAIDefault = true
	}
	if p.Local {
		d.APIKey = p.ID
	}
	return d
}

func IsLocalURL(u string) bool {
	s := strings.ToLower(u)
	return strings.Contains(s, "127.0.0.1") || strings.Contains(s, "localhost") || strings.Contains(s, "[::1]")
}
