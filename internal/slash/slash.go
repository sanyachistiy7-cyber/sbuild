package slash

import (
	"fmt"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/session"
	"github.com/sanyachistiy7-cyber/sbuild/internal/skills"
)

type Kind int

const (
	None Kind = iota
	Help
	New
	Resume
	Model
	Yolo
	Compact
	Session
	Context
	Quit
	Skill
	Theme
	Plan
	Memory
	Hooks
	Dashboard
	Setup
	Unknown
)

type Result struct {
	Kind    Kind
	Handled bool
	Info    string
	Arg     string
	Skill   skills.Skill
}

func Parse(line string, cfg config.Config, catalog []skills.Skill) Result {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "/") {
		return Result{}
	}
	fields := strings.Fields(line)
	cmd := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	arg := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
	switch cmd {
	case "help", "h", "?":
		return Result{Kind: Help, Handled: true, Info: helpText()}
	case "new", "clear":
		return Result{Kind: New, Handled: true}
	case "resume":
		return Result{Kind: Resume, Handled: true, Arg: arg}
	case "model", "m":
		if arg == "" {
			return Result{Kind: Model, Handled: true, Info: listModels(cfg)}
		}
		return Result{Kind: Model, Handled: true, Arg: arg}
	case "yolo", "always-approve":
		return Result{Kind: Yolo, Handled: true}
	case "compact":
		return Result{Kind: Compact, Handled: true, Arg: arg}
	case "session", "status", "info":
		return Result{Kind: Session, Handled: true}
	case "context":
		return Result{Kind: Context, Handled: true}
	case "quit", "exit", "q":
		return Result{Kind: Quit, Handled: true}
	case "theme", "t":
		return Result{Kind: Theme, Handled: true, Arg: arg}
	case "plan":
		return Result{Kind: Plan, Handled: true, Arg: arg}
	case "memory":
		return Result{Kind: Memory, Handled: true, Arg: arg}
	case "hooks":
		return Result{Kind: Hooks, Handled: true}
	case "dashboard", "sessions":
		return Result{Kind: Dashboard, Handled: true, Info: listSessions(cfg)}
	case "setup", "ai", "provider":
		return Result{Kind: Setup, Handled: true, Info: "Чтобы сменить ИИ, выйди (/quit) и запусти:\n  .\\sbuild.exe\nили отдельно:\n  .\\sbuild.exe setup"}
	}
	if sk, ok := skills.Find(catalog, cmd); ok && sk.Invocable {
		return Result{Kind: Skill, Handled: true, Skill: sk, Arg: arg}
	}
	return Result{Kind: Unknown, Handled: true, Info: fmt.Sprintf("unknown command /%s — try /help", cmd)}
}

func helpText() string {
	return strings.TrimSpace(`
/help              this list
/new               start a new session
/resume [id]       resume a session (latest if omitted)
/model [name]      list or switch models
/yolo              toggle always-approve
/compact [note]    compact old tool results (and summarize if needed)
/theme [name]      list or switch theme (night, day, tokyo, rosepine)
/plan [task]       enter plan mode (optionally start a planning turn)
/memory [on|off]   show or toggle durable memory
/hooks             list loaded hooks
/dashboard         recent sessions and background subagents
/setup             как сменить ИИ и API-ключ
/session           session id, model, cwd
/context           rough token estimate
/quit              exit
`) + "\n"
}

func listSessions(cfg config.Config) string {
	list, err := session.List(cfg.SessionsDir(), "")
	if err != nil {
		return err.Error()
	}
	if len(list) == 0 {
		return "no sessions on disk"
	}
	var b strings.Builder
	b.WriteString("Sessions:\n")
	n := len(list)
	if n > 15 {
		n = 15
	}
	for _, s := range list[:n] {
		fmt.Fprintf(&b, "  %s  %s  %s  %s\n", s.ID, s.ModTime.Format("15:04 Jan 02"), s.Model, s.Preview)
	}
	return b.String()
}

func listModels(cfg config.Config) string {
	var b strings.Builder
	b.WriteString("Models:\n")
	for id, def := range cfg.ModelDefs {
		mark := " "
		if id == cfg.Model || (cfg.Model == "" && id == cfg.Models.Default) {
			mark = "*"
		}
		name := def.Name
		if name == "" {
			name = def.Model
		}
		fmt.Fprintf(&b, " %s %-16s %s  %s\n", mark, id, name, def.BaseURL)
	}
	return b.String()
}
