package plugins

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

type Manifest struct {
	Name        string `toml:"name" json:"name"`
	Description string `toml:"description" json:"description"`
}

type Installed struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Dir     string `json:"dir"`
	Trusted bool   `json:"trusted"`
}

type Marketplace struct {
	Name string `json:"name"`
	Git  string `json:"git,omitempty"`
	Path string `json:"path,omitempty"`
}

type State struct {
	Marketplaces []Marketplace `json:"marketplaces"`
	Installed    []Installed   `json:"installed"`
}

type CatalogPlugin struct {
	Name        string `toml:"name"`
	Description string `toml:"description"`
	Path        string `toml:"path"`
}

func statePath(cfg config.Config) string {
	return filepath.Join(cfg.PluginsDir(), "state.json")
}

func LoadState(cfg config.Config) State {
	var st State
	data, err := os.ReadFile(statePath(cfg))
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	return st
}

func saveState(cfg config.Config, st State) error {
	if err := os.MkdirAll(cfg.PluginsDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(statePath(cfg), data, 0o644)
}

func SkillDirs(cfg config.Config) []string {
	st := LoadState(cfg)
	var out []string
	for _, p := range st.Installed {
		if !p.Trusted {
			continue
		}
		out = append(out, filepath.Join(p.Dir, "skills"))
	}
	return out
}

func HookDirs(cfg config.Config) []string {
	st := LoadState(cfg)
	var out []string
	for _, p := range st.Installed {
		if !p.Trusted {
			continue
		}
		out = append(out, filepath.Join(p.Dir, "hooks"))
	}
	return out
}

func Install(cfg config.Config, source string, trust bool) (Installed, error) {
	if !trust {
		return Installed{}, fmt.Errorf("refusing to install without --trust (plugins load skills and hooks)")
	}
	src := strings.TrimSpace(source)
	name, from, err := materialize(cfg, src)
	if err != nil {
		return Installed{}, err
	}
	dest := filepath.Join(cfg.PluginsDir(), "installed", name)
	_ = os.RemoveAll(dest)
	if err := copyTree(from, dest); err != nil {
		return Installed{}, err
	}
	mf, err := readManifest(dest)
	if err == nil && mf.Name != "" {
		named := filepath.Join(cfg.PluginsDir(), "installed", sanitize(mf.Name))
		if named != dest {
			_ = os.RemoveAll(named)
			if err := os.Rename(dest, named); err == nil {
				dest = named
				name = sanitize(mf.Name)
			}
		}
	}
	inst := Installed{Name: name, Source: src, Dir: dest, Trusted: true}
	st := LoadState(cfg)
	var kept []Installed
	for _, p := range st.Installed {
		if !strings.EqualFold(p.Name, inst.Name) {
			kept = append(kept, p)
		}
	}
	st.Installed = append(kept, inst)
	return inst, saveState(cfg, st)
}

func Remove(cfg config.Config, name string) error {
	st := LoadState(cfg)
	var kept []Installed
	found := false
	for _, p := range st.Installed {
		if strings.EqualFold(p.Name, name) {
			_ = os.RemoveAll(p.Dir)
			found = true
			continue
		}
		kept = append(kept, p)
	}
	if !found {
		return fmt.Errorf("plugin %q not installed", name)
	}
	st.Installed = kept
	return saveState(cfg, st)
}

func AddMarketplace(cfg config.Config, name, git, path string) error {
	st := LoadState(cfg)
	for _, m := range st.Marketplaces {
		if strings.EqualFold(m.Name, name) {
			return fmt.Errorf("marketplace %q already exists", name)
		}
	}
	st.Marketplaces = append(st.Marketplaces, Marketplace{Name: name, Git: git, Path: path})
	return saveState(cfg, st)
}

func ListCatalog(cfg config.Config, marketplace string) ([]CatalogPlugin, error) {
	st := LoadState(cfg)
	var mp Marketplace
	found := false
	for _, m := range st.Marketplaces {
		if marketplace == "" || strings.EqualFold(m.Name, marketplace) {
			mp = m
			found = true
			if marketplace != "" {
				break
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("no marketplace configured")
	}
	root, err := marketplaceRoot(cfg, mp)
	if err != nil {
		return nil, err
	}
	return readCatalog(root)
}

func materialize(cfg config.Config, src string) (name, dir string, err error) {
	if fi, e := os.Stat(src); e == nil && fi.IsDir() {
		abs, _ := filepath.Abs(src)
		return sanitize(filepath.Base(abs)), abs, nil
	}
	gitURL := src
	if !strings.Contains(src, "://") && !strings.HasPrefix(src, "git@") && strings.Count(src, "/") == 1 {
		gitURL = "https://github.com/" + src + ".git"
	}
	if strings.Contains(gitURL, "://") || strings.HasPrefix(gitURL, "git@") {
		cache := filepath.Join(cfg.PluginsDir(), "cache", sanitize(src))
		_ = os.RemoveAll(cache)
		cmd := exec.Command("git", "clone", "--depth", "1", gitURL, cache)
		out, e := cmd.CombinedOutput()
		if e != nil {
			return "", "", fmt.Errorf("git clone: %v: %s", e, strings.TrimSpace(string(out)))
		}
		return sanitize(filepath.Base(strings.TrimSuffix(gitURL, ".git"))), cache, nil
	}
	return "", "", fmt.Errorf("unknown plugin source %q (need a local folder, git URL, or owner/repo)", src)
}

func marketplaceRoot(cfg config.Config, mp Marketplace) (string, error) {
	if mp.Path != "" {
		return expand(mp.Path), nil
	}
	if mp.Git == "" {
		return "", fmt.Errorf("marketplace %s has no git or path", mp.Name)
	}
	cache := filepath.Join(cfg.PluginsDir(), "markets", sanitize(mp.Name))
	_ = os.MkdirAll(filepath.Dir(cache), 0o755)
	if _, err := os.Stat(filepath.Join(cache, ".git")); err == nil {
		cmd := exec.Command("git", "-C", cache, "pull", "--ff-only")
		_ = cmd.Run()
		return cache, nil
	}
	_ = os.RemoveAll(cache)
	cmd := exec.Command("git", "clone", "--depth", "1", mp.Git, cache)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git clone marketplace: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return cache, nil
}

func readCatalog(root string) ([]CatalogPlugin, error) {
	for _, name := range []string{"marketplace.toml", "plugins.toml"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		var doc struct {
			Plugins []CatalogPlugin `toml:"plugins"`
		}
		if err := toml.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		return doc.Plugins, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []CatalogPlugin
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if _, err := readManifest(dir); err == nil {
			out = append(out, CatalogPlugin{Name: e.Name(), Path: e.Name()})
		}
	}
	return out, nil
}

func readManifest(dir string) (Manifest, error) {
	for _, name := range []string{"plugin.toml", "PLUGIN.toml"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var m Manifest
		if err := toml.Unmarshal(data, &m); err != nil {
			return Manifest{}, err
		}
		if m.Name == "" {
			m.Name = filepath.Base(dir)
		}
		return m, nil
	}
	return Manifest{}, fmt.Errorf("no plugin.toml in %s", dir)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(os.PathSeparator)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

func sanitize(s string) string {
	s = strings.TrimSuffix(s, ".git")
	s = strings.ReplaceAll(s, "\\", "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "plugin"
	}
	return out
}

func expand(p string) string {
	if strings.HasPrefix(p, "~") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}
