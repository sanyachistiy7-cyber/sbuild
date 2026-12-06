package permissions

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func (g *Gate) Persist(path string) {
	g.mu.Lock()
	g.persistPath = path
	g.mu.Unlock()
	g.load()
}

func (g *Gate) load() {
	g.mu.Lock()
	path := g.persistPath
	g.mu.Unlock()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var grants map[string]bool
	if json.Unmarshal(data, &grants) != nil {
		return
	}
	g.mu.Lock()
	if g.grants == nil {
		g.grants = map[string]bool{}
	}
	for k, v := range grants {
		if v {
			g.grants[k] = true
		}
	}
	g.mu.Unlock()
}

func (g *Gate) save() {
	g.mu.Lock()
	path := g.persistPath
	cp := map[string]bool{}
	for k, v := range g.grants {
		cp[k] = v
	}
	g.mu.Unlock()
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}
