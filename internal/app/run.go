package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/agent"
	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/setup"
	"github.com/sanyachistiy7-cyber/sbuild/internal/ui"
)

func Run(cfg config.Config, headless bool) error {
	closeLog, err := setupLog(cfg)
	if err != nil {
		return err
	}
	defer closeLog()

	if !headless && setup.IsTTY() {
		cfg, err = setup.Run(cfg, os.Stdin, os.Stdout)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}

	rt, err := Bootstrap(cfg, !headless)
	if err != nil {
		return err
	}
	defer rt.Close()

	if headless {
		return runHeadless(cfg, rt.Agent)
	}
	return ui.Run(cfg, rt.Agent, cfg.Prompt)
}

func runHeadless(cfg config.Config, ag *agent.Agent) error {
	if strings.TrimSpace(cfg.Prompt) == "" {
		return fmt.Errorf("headless mode requires -p or a prompt argument")
	}
	ctx := context.Background()
	var out strings.Builder
	err := ag.Run(ctx, cfg.Prompt, func(ev agent.Event) {
		switch ev.Kind {
		case agent.KindText:
			fmt.Fprint(os.Stdout, ev.Text)
			out.WriteString(ev.Text)
		case agent.KindToolStart:
			fmt.Fprintf(os.Stderr, "\n▸ %s %s\n", ev.Tool, ev.Detail)
		case agent.KindToolEnd:
			if !ev.OK {
				fmt.Fprintf(os.Stderr, "  ! %s\n", ev.Detail)
			}
		case agent.KindError:
			fmt.Fprintf(os.Stderr, "\nerror: %s\n", ev.Text)
		}
	})
	if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
		fmt.Fprintln(os.Stdout)
	}
	return err
}

func setupLog(cfg config.Config) (func(), error) {
	path := filepath.Join(cfg.LogsDir(), "sbuild.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	h := slog.NewTextHandler(io.MultiWriter(f), &slog.HandlerOptions{Level: slog.LevelInfo})
	slog.SetDefault(slog.New(h))
	return func() { _ = f.Close() }, nil
}
