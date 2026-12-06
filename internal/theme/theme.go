package theme

import (
	"os"
	"path/filepath"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

type Theme struct {
	Name      string
	User      string
	Assistant string
	Tool      string
	Error     string
	Muted     string
	Accent    string
	StatusBg  string
	StatusFg  string
}

func Names() []string {
	return []string{"night", "day", "tokyo", "rosepine"}
}

func Builtin(name string) Theme {
	switch Normalize(name) {
	case "day", "light", "grokday":
		return Theme{
			Name: "day", User: "#005f87", Assistant: "#5f00af", Tool: "#af5f00",
			Error: "#af0000", Muted: "#6c6c6c", Accent: "#0087af",
			StatusBg: "#e4e4e4", StatusFg: "#1c1c1c",
		}
	case "tokyo", "tokyonight":
		return Theme{
			Name: "tokyo", User: "#7dcfff", Assistant: "#bb9af7", Tool: "#e0af68",
			Error: "#f7768e", Muted: "#565f89", Accent: "#7aa2f7",
			StatusBg: "#16161e", StatusFg: "#c0caf5",
		}
	case "rosepine", "rose-pine", "rosepinemoon":
		return Theme{
			Name: "rosepine", User: "#9ccfd8", Assistant: "#c4a7e7", Tool: "#f6c177",
			Error: "#eb6f92", Muted: "#6e6a86", Accent: "#c4a7e7",
			StatusBg: "#1f1d2e", StatusFg: "#e0def4",
		}
	default:
		return Theme{
			Name: "night", User: "#5fd7ff", Assistant: "#87afff", Tool: "#ffd787",
			Error: "#ff5f5f", Muted: "#808080", Accent: "#87afff",
			StatusBg: "#303030", StatusFg: "#ffffff",
		}
	}
}

func Normalize(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "-", "")
	return s
}

func Load(name, home string) Theme {
	th := Builtin(name)
	path := filepath.Join(home, "themes", th.Name+".toml")
	custom := filepath.Join(home, "theme.toml")
	th = overlayFile(th, path)
	th = overlayFile(th, custom)
	return th
}

func overlayFile(th Theme, path string) Theme {
	data, err := os.ReadFile(path)
	if err != nil {
		return th
	}
	var raw map[string]string
	if err := toml.Unmarshal(data, &raw); err != nil {
		return th
	}
	set := func(dst *string, keys ...string) {
		for _, k := range keys {
			if v := raw[k]; v != "" {
				*dst = v
				return
			}
		}
	}
	set(&th.User, "user")
	set(&th.Assistant, "assistant")
	set(&th.Tool, "tool")
	set(&th.Error, "error")
	set(&th.Muted, "muted")
	set(&th.Accent, "accent")
	set(&th.StatusBg, "status_bg", "statusbg")
	set(&th.StatusFg, "status_fg", "statusfg")
	return th
}

func Next(current string) string {
	list := Names()
	cur := Builtin(current).Name
	for i, n := range list {
		if n == cur {
			return list[(i+1)%len(list)]
		}
	}
	return list[0]
}
