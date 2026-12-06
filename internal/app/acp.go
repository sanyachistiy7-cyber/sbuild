package app

import (
	"context"
	"os"

	"github.com/sanyachistiy7-cyber/sbuild/internal/acp"
	"github.com/sanyachistiy7-cyber/sbuild/internal/agent"
	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func acpFactory(cfg config.Config) (*acp.Handle, error) {
	rt, err := Bootstrap(cfg, false)
	if err != nil {
		return nil, err
	}
	id := ""
	if rt.Agent != nil && rt.Agent.Session != nil {
		id = rt.Agent.Session.ID
	}
	return &acp.Handle{
		ID:    id,
		CWD:   cfg.CWD,
		Close: rt.Close,
		Run: func(ctx context.Context, prompt string, h func(acp.Event)) error {
			return rt.Agent.Run(ctx, prompt, func(ev agent.Event) {
				h(acp.Event{Kind: string(ev.Kind), Text: ev.Text, Tool: ev.Tool, Detail: ev.Detail, OK: ev.OK})
			})
		},
	}, nil
}

func RunACPStdio(cfg config.Config) error {
	closeLog, err := setupLog(cfg)
	if err != nil {
		return err
	}
	defer closeLog()
	return acp.ServeStdio(cfg, acpFactory, os.Stdin, os.Stdout)
}

func RunACPServe(cfg config.Config, bind, secret string) error {
	closeLog, err := setupLog(cfg)
	if err != nil {
		return err
	}
	defer closeLog()
	return acp.ServeHTTP(cfg, acpFactory, bind, secret)
}
