package llm

import (
	"fmt"
	"strings"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func NewProvider(cfg config.Config, def config.ModelDef) (Provider, error) {
	httpCfg := HTTPConfig{
		BaseURL:     def.BaseURL,
		APIKey:      cfg.ResolveAPIKey(def),
		MaxRetries:  cfg.Models.MaxRetries,
		IdleTimeout: time.Duration(cfg.Models.IdleTimeoutSecs) * time.Second,
	}
	backend := strings.ToLower(strings.TrimSpace(def.APIBackend))
	if backend == "" {
		backend = config.APIBackendChatCompletions
	}
	switch backend {
	case config.APIBackendChatCompletions, "openai", "openai_compat":
		return NewOpenAI(httpCfg), nil
	case config.APIBackendMessages, "anthropic", "claude":
		return NewAnthropic(httpCfg), nil
	case config.APIBackendGemini, "google":
		return NewGemini(httpCfg), nil
	default:
		return nil, fmt.Errorf("unsupported api_backend %q (chat_completions, messages, gemini)", def.APIBackend)
	}
}
