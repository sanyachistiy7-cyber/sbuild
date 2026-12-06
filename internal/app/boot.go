package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/agent"
	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/hooks"
	"github.com/sanyachistiy7-cyber/sbuild/internal/llm"
	"github.com/sanyachistiy7-cyber/sbuild/internal/mcp"
	"github.com/sanyachistiy7-cyber/sbuild/internal/memory"
	"github.com/sanyachistiy7-cyber/sbuild/internal/permissions"
	"github.com/sanyachistiy7-cyber/sbuild/internal/plugins"
	"github.com/sanyachistiy7-cyber/sbuild/internal/sandbox"
	"github.com/sanyachistiy7-cyber/sbuild/internal/session"
	"github.com/sanyachistiy7-cyber/sbuild/internal/skills"
	"github.com/sanyachistiy7-cyber/sbuild/internal/tools"
	"github.com/sanyachistiy7-cyber/sbuild/internal/worktree"
)

type Runtime struct {
	Cfg   config.Config
	Agent *agent.Agent
	close []func()
}

func (r *Runtime) Close() {
	if r == nil {
		return
	}
	for i := len(r.close) - 1; i >= 0; i-- {
		r.close[i]()
	}
}

func Bootstrap(cfg config.Config, interactive bool) (*Runtime, error) {
	if strings.TrimSpace(cfg.Worktree) != "" {
		path, _, err := worktree.Add(cfg.CWD, cfg.Worktree)
		if err != nil {
			return nil, fmt.Errorf("worktree: %w", err)
		}
		slog.Info("using git worktree", "path", path)
		fmt.Fprintf(os.Stderr, "worktree: %s\n", path)
		cfg.CWD = path
	}
	model, err := cfg.SelectedModel()
	if err != nil {
		return nil, err
	}
	if key := cfg.ResolveAPIKey(model); key == "" {
		slog.Warn("no api key resolved; local servers such as Ollama may still work")
	}
	if n := sandbox.New(cfg.Sandbox.Profile, cfg.CWD, cfg.Home).Note(); n != "" {
		slog.Info(n)
	}

	prov, err := llm.NewProvider(cfg, model)
	if err != nil {
		return nil, err
	}

	todos := &tools.TodoWrite{}
	reg := tools.Default(cfg, todos)
	var mem *memory.Store
	if cfg.Memory.Enabled {
		mem = memory.Open(cfg)
		reg.Add(&tools.MemorySearch{Store: mem})
		reg.Add(&tools.MemoryWrite{Store: mem})
	}

	skillOpts := skills.Options{
		Claude: cfg.Compat.Claude.Skills,
		Cursor: cfg.Compat.Cursor.Skills,
		Extra:  plugins.SkillDirs(cfg),
	}
	catalog := skills.Discover(cfg.CWD, cfg.Home, skillOpts)
	hookSet := hooks.Load(cfg, plugins.HookDirs(cfg)...)
	hookSet.SessionStart(context.Background())

	mcpMgr, mcpTools, err := mcp.Start(context.Background(), cfg)
	if err != nil {
		slog.Warn("mcp start", "err", err)
	}
	for _, t := range mcpTools {
		reg.Add(t)
	}

	sess, msgs, err := openSession(cfg)
	if err != nil {
		if mcpMgr != nil {
			mcpMgr.Close()
		}
		return nil, err
	}

	var ask permissions.Prompter
	if !interactive {
		if cfg.Yolo {
			ask = permissions.AutoAllow{}
		} else {
			ask = permissions.AutoDeny{}
		}
	}
	gate := permissions.New(cfg.Yolo, ask)
	gate.Persist(cfg.GrantsFile())

	ag := &agent.Agent{
		Cfg:      cfg,
		Provider: prov,
		Tools:    reg,
		Gate:     gate,
		Session:  sess,
		Skills:   catalog,
		Messages: msgs,
		Hooks:    hookSet,
		Memory:   mem,
	}
	if sess != nil {
		hookSet.Session = sess.ID
	}
	ag.AttachExtraTools()

	rt := &Runtime{Cfg: cfg, Agent: ag}
	if sess != nil {
		rt.close = append(rt.close, func() { _ = sess.Close() })
	}
	if mcpMgr != nil {
		rt.close = append(rt.close, mcpMgr.Close)
	}
	return rt, nil
}

func openSession(cfg config.Config) (*session.Session, []llm.Message, error) {
	dir := cfg.SessionsDir()
	switch {
	case cfg.Resume != "":
		return session.Open(session.PathFor(dir, cfg.Resume))
	case cfg.Continue:
		info, err := session.Latest(dir, cfg.CWD)
		if err != nil {
			return nil, nil, err
		}
		return session.Open(info.Path)
	default:
		s, err := session.Create(dir, cfg.CWD, cfg.Model)
		return s, nil, err
	}
}
