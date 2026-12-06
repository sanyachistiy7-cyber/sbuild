package setup

import (
	"os"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func NeedsCredentials(cfg config.Config) bool {
	def, err := cfg.SelectedModel()
	if err != nil {
		return true
	}
	if IsLocalURL(def.BaseURL) {
		return false
	}
	return strings.TrimSpace(cfg.ResolveAPIKey(def)) == ""
}

func Apply(cfg config.Config, p Provider, apiKey, modelID, baseURL string) (config.Config, error) {
	def := p.Def()
	if strings.TrimSpace(modelID) != "" {
		def.Model = strings.TrimSpace(modelID)
	}
	if strings.TrimSpace(baseURL) != "" {
		def.BaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
	key := strings.TrimSpace(apiKey)
	if key != "" {
		def.APIKey = key
		if len(def.EnvKey) > 0 {
			_ = os.Setenv(def.EnvKey[0], key)
		}
	} else if p.Local && def.APIKey == "" {
		def.APIKey = p.ID
	}
	id := p.ID
	if cfg.ModelDefs == nil {
		cfg.ModelDefs = map[string]config.ModelDef{}
	}
	cfg.ModelDefs[id] = def
	cfg.Model = id
	cfg.Models.Default = id
	if err := config.SaveUserModel(cfg.Home, id, def); err != nil {
		return cfg, err
	}
	return cfg, nil
}
