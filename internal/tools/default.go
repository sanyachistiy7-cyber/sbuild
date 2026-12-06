package tools

import (
	"strings"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/sandbox"
)

func Default(cfg config.Config, todos *TodoWrite) *Registry {
	if todos == nil {
		todos = &TodoWrite{}
	}
	pol := sandbox.New(cfg.Sandbox.Profile, cfg.CWD, cfg.Home)
	r := NewRegistry(
		&ReadFile{CWD: cfg.CWD, MaxBytes: cfg.Tools.ReadMaxBytes, Sandbox: pol},
		&WriteFile{CWD: cfg.CWD, Sandbox: pol},
		&SearchReplace{CWD: cfg.CWD, Sandbox: pol},
		&ListDir{CWD: cfg.CWD, Sandbox: pol},
		&Grep{CWD: cfg.CWD, RespectGitignore: cfg.Tools.RespectGitignore},
		&Shell{
			CWD:      cfg.CWD,
			MaxBytes: cfg.Tools.ShellMaxBytes,
			Timeout:  time.Duration(cfg.Tools.ShellTimeoutSecs) * time.Second,
			Sandbox:  pol,
		},
		todos,
	)
	if strings.ToLower(cfg.Tools.WebProvider) != "off" && cfg.Tools.WebProvider != "none" {
		r.Add(&WebSearch{Provider: cfg.Tools.WebProvider})
		r.Add(&WebFetch{MaxBytes: cfg.Tools.FetchMaxBytes})
	}
	return r
}
