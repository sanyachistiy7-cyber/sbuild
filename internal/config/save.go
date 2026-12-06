package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// SaveUserModel merges a model definition into ~/.sbuild/config.toml and sets it as default.
func SaveUserModel(home, id string, def ModelDef) error {
	path := filepath.Join(home, "config.toml")
	doc := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		_ = toml.Unmarshal(data, &doc)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	models, _ := asMap(doc["models"])
	if models == nil {
		models = map[string]any{}
	}
	models["default"] = id
	doc["models"] = models

	table, _ := asMap(doc["model"])
	if table == nil {
		table = map[string]any{}
	}
	entry, _ := asMap(table[id])
	if entry == nil {
		entry = map[string]any{}
	}
	if def.Model != "" {
		entry["model"] = def.Model
	}
	if def.BaseURL != "" {
		entry["base_url"] = strings.TrimRight(def.BaseURL, "/")
	}
	if def.Name != "" {
		entry["name"] = def.Name
	}
	if def.Description != "" {
		entry["description"] = def.Description
	}
	if def.APIBackend != "" {
		entry["api_backend"] = def.APIBackend
	}
	if def.ContextWindow > 0 {
		entry["context_window"] = int64(def.ContextWindow)
	}
	if len(def.EnvKey) == 1 {
		entry["env_key"] = def.EnvKey[0]
	} else if len(def.EnvKey) > 1 {
		arr := make([]any, len(def.EnvKey))
		for i, k := range def.EnvKey {
			arr[i] = k
		}
		entry["env_key"] = arr
	}
	if strings.TrimSpace(def.APIKey) != "" {
		entry["api_key"] = def.APIKey
	}
	table[id] = entry
	doc["model"] = table

	out, err := toml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o600)
}

func asMap(v any) (map[string]any, bool) {
	switch t := v.(type) {
	case map[string]any:
		return t, true
	default:
		return nil, false
	}
}
