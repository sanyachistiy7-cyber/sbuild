package skills

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Skill struct {
	Name        string
	Description string
	Body        string
	Path        string
	Invocable   bool
}

type Options struct {
	Claude bool
	Cursor bool
	Extra  []string
}

var vendorSkip = map[string]bool{
	"shell": true, "canvas": true, "statusline": true,
}

func Discover(cwd, userHome string, opt ...Options) []Skill {
	var o Options
	if len(opt) > 0 {
		o = opt[0]
	}
	var roots []string
	roots = append(roots, filepath.Join(cwd, ".sbuild", "skills"))
	roots = append(roots, filepath.Join(cwd, ".agents", "skills"))
	if repo := findRepoRoot(cwd); repo != "" && repo != cwd {
		roots = append(roots, filepath.Join(repo, ".sbuild", "skills"))
		roots = append(roots, filepath.Join(repo, ".agents", "skills"))
	}
	if o.Claude {
		roots = append(roots, filepath.Join(cwd, ".claude", "skills"))
		if home, err := os.UserHomeDir(); err == nil {
			roots = append(roots, filepath.Join(home, ".claude", "skills"))
		}
	}
	if o.Cursor {
		roots = append(roots, filepath.Join(cwd, ".cursor", "skills"))
		if home, err := os.UserHomeDir(); err == nil {
			roots = append(roots, filepath.Join(home, ".cursor", "skills"))
		}
	}
	roots = append(roots, filepath.Join(userHome, "skills"))
	roots = append(roots, o.Extra...)

	seen := map[string]bool{}
	var out []Skill
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !strings.EqualFold(d.Name(), "SKILL.md") {
				return nil
			}
			sk, err := ParseFile(path)
			if err != nil || sk.Name == "" {
				return nil
			}
			key := strings.ToLower(sk.Name)
			if vendorSkip[key] {
				return nil
			}
			if seen[key] {
				return nil
			}
			seen[key] = true
			out = append(out, sk)
			return nil
		})
	}
	return out
}

func ParseFile(path string) (Skill, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, err
	}
	return Parse(path, data)
}

func Parse(path string, data []byte) (Skill, error) {
	sk := Skill{Path: path, Invocable: true}
	rest := data
	if bytes.HasPrefix(rest, []byte("---")) {
		rest = rest[3:]
		if i := bytes.Index(rest, []byte("\n---")); i >= 0 {
			fm := rest[:i]
			body := rest[i+4:]
			body = bytes.TrimPrefix(body, []byte("\n"))
			var meta struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
				Invocable   *bool  `yaml:"user-invocable"`
			}
			if err := yaml.Unmarshal(fm, &meta); err == nil {
				sk.Name = meta.Name
				sk.Description = meta.Description
				if meta.Invocable != nil {
					sk.Invocable = *meta.Invocable
				}
			}
			rest = body
		}
	}
	sk.Body = string(rest)
	if sk.Name == "" {
		sk.Name = filepath.Base(filepath.Dir(path))
	}
	return sk, nil
}

func Catalog(skills []Skill) string {
	if len(skills) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Available skills (name — description). Load the full body only when relevant:\n")
	for _, s := range skills {
		b.WriteString("- ")
		b.WriteString(s.Name)
		if s.Description != "" {
			b.WriteString(" — ")
			b.WriteString(s.Description)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func Match(skills []Skill, user string) []Skill {
	u := strings.ToLower(user)
	var out []Skill
	for _, s := range skills {
		if s.Description == "" {
			continue
		}
		for _, word := range strings.Fields(strings.ToLower(s.Description)) {
			word = strings.Trim(word, ".,;:()[]")
			if len(word) < 4 {
				continue
			}
			if strings.Contains(u, word) {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

func Find(skills []Skill, name string) (Skill, bool) {
	name = strings.TrimPrefix(strings.ToLower(name), "/")
	for _, s := range skills {
		if strings.ToLower(s.Name) == name {
			return s, true
		}
	}
	return Skill{}, false
}

func findRepoRoot(cwd string) string {
	dir := cwd
	for {
		if fileExists(filepath.Join(dir, ".git")) || fileExists(filepath.Join(dir, ".sbuild")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
