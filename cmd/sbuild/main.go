package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sanyachistiy7-cyber/sbuild/internal/app"
	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/plugins"
	"github.com/sanyachistiy7-cyber/sbuild/internal/session"
	"github.com/sanyachistiy7-cyber/sbuild/internal/setup"
	"github.com/sanyachistiy7-cyber/sbuild/internal/version"
	"github.com/sanyachistiy7-cyber/sbuild/internal/webui"
)

func main() {
	if err := rootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func rootCmd() *cobra.Command {
	var (
		prompt   string
		model    string
		yolo     bool
		cwd      string
		cont     bool
		resume   string
		headless bool
		home     string
		sandbox  string
		worktree string
	)
	cmd := &cobra.Command{
		Use:           "sbuild [prompt]",
		Short:         "S Build — terminal coding agent",
		Long:          "S Build talks to any OpenAI-compatible model and works in your repo with files and a shell.",
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			argPrompt := strings.TrimSpace(strings.Join(args, " "))
			if prompt == "" && argPrompt != "" {
				prompt = argPrompt
			}
			if cmd.Flags().Changed("p") || cmd.Flags().Changed("prompt") {
				headless = true
			}
			flags := config.Flags{
				Home:     home,
				CWD:      cwd,
				Model:    model,
				Yolo:     yolo,
				YoloSet:  cmd.Flags().Changed("yolo"),
				Prompt:   prompt,
				Continue: cont,
				Resume:   resume,
				Sandbox:  sandbox,
				Worktree: worktree,
			}
			cfg, err := config.Load(flags)
			if err != nil {
				return err
			}
			wantGUI := !headless && argPrompt == "" && resume == "" && !cont &&
				!cmd.Flags().Changed("p") && !cmd.Flags().Changed("prompt")
			if wantGUI {
				return webui.Run(cfg)
			}
			return app.Run(cfg, headless)
		},
	}
	cmd.Flags().StringVarP(&prompt, "prompt", "p", "", "run one prompt and exit (headless)")
	cmd.Flags().StringVarP(&model, "model", "m", "", "model id from config")
	cmd.Flags().BoolVar(&yolo, "yolo", false, "auto-approve edits and shell")
	cmd.Flags().StringVar(&cwd, "cwd", "", "project directory")
	cmd.Flags().BoolVarP(&cont, "continue", "c", false, "continue the last session for this directory")
	cmd.Flags().StringVar(&resume, "resume", "", "resume a session id")
	cmd.Flags().StringVar(&home, "home", "", "override SBUILD_HOME")
	cmd.Flags().StringVar(&sandbox, "sandbox", "", "off, workspace, read-only, or strict")
	cmd.Flags().StringVar(&worktree, "worktree", "", "run in a new git worktree with this name")
	cmd.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println("sbuild", version.Version)
		},
	})
	cmd.AddCommand(mcpCmd())
	cmd.AddCommand(pluginCmd())
	cmd.AddCommand(agentCmd())
	cmd.AddCommand(sessionsCmd())
	cmd.AddCommand(setupCmd())
	cmd.AddCommand(&cobra.Command{
		Use:   "tui",
		Short: "Старый интерфейс в терминале",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			return app.Run(cfg, false)
		},
	})
	return cmd
}

func setupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Выбрать ИИ и сохранить API-ключ",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			cfg, err = setup.Run(cfg, os.Stdin, os.Stdout)
			if err != nil {
				return err
			}
			fmt.Println("Конфиг записан в", cfg.Home)
			fmt.Println("Запуск:  .\\sbuild.exe")
			return nil
		},
	}
}

func mcpCmd() *cobra.Command {
	c := &cobra.Command{Use: "mcp", Short: "Manage MCP servers"}
	c.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List configured MCP servers",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			if len(cfg.MCPServers) == 0 {
				fmt.Println("no MCP servers configured")
				return nil
			}
			for name, srv := range cfg.MCPServers {
				state := "on"
				if !srv.IsEnabled() {
					state = "off"
				}
				kind := "stdio " + srv.Command
				if srv.URL != "" {
					kind = "http " + srv.URL
				}
				fmt.Printf("%s\t%s\t%s\n", name, state, kind)
			}
			return nil
		},
	})
	return c
}

func pluginCmd() *cobra.Command {
	c := &cobra.Command{Use: "plugin", Short: "Install and manage plugins"}
	var trust bool
	inst := &cobra.Command{
		Use:   "install <path|git|owner/repo>",
		Short: "Install a plugin (requires --trust)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			p, err := plugins.Install(cfg, args[0], trust)
			if err != nil {
				return err
			}
			fmt.Printf("installed %s from %s\n", p.Name, p.Source)
			return nil
		},
	}
	inst.Flags().BoolVar(&trust, "trust", false, "trust hooks and skills from this plugin")
	c.AddCommand(inst)
	c.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List installed plugins",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			st := plugins.LoadState(cfg)
			if len(st.Installed) == 0 {
				fmt.Println("no plugins installed")
				return nil
			}
			for _, p := range st.Installed {
				trust := "untrusted"
				if p.Trusted {
					trust = "trusted"
				}
				fmt.Printf("%s\t%s\t%s\n", p.Name, trust, p.Source)
			}
			return nil
		},
	})
	c.AddCommand(&cobra.Command{
		Use:   "remove <name>",
		Short: "Remove an installed plugin",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			return plugins.Remove(cfg, args[0])
		},
	})
	mkt := &cobra.Command{Use: "marketplace", Short: "Plugin marketplaces"}
	mkt.AddCommand(&cobra.Command{
		Use:   "add <name> <git-or-path>",
		Short: "Add a marketplace source",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			git, path := args[1], ""
			if !strings.Contains(git, "://") && !strings.HasPrefix(git, "git@") {
				if fi, err := os.Stat(git); err == nil && fi.IsDir() {
					path, git = git, ""
				} else if strings.Count(git, "/") == 1 {
					git = "https://github.com/" + git + ".git"
				}
			}
			return plugins.AddMarketplace(cfg, args[0], git, path)
		},
	})
	mkt.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List marketplace sources",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			st := plugins.LoadState(cfg)
			if len(st.Marketplaces) == 0 {
				fmt.Println("no marketplaces")
				return nil
			}
			for _, m := range st.Marketplaces {
				src := m.Git
				if src == "" {
					src = m.Path
				}
				fmt.Printf("%s\t%s\n", m.Name, src)
			}
			return nil
		},
	})
	c.AddCommand(mkt)
	return c
}

func agentCmd() *cobra.Command {
	var yolo bool
	var bind, secret, model, cwd, home, sandbox string
	c := &cobra.Command{
		Use:   "agent",
		Short: "ACP agent mode for editors and servers",
	}
	stdio := &cobra.Command{
		Use:   "stdio",
		Short: "JSON-RPC on stdin/stdout (ACP)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{Home: home, CWD: cwd, Model: model, Yolo: yolo, YoloSet: cmd.Flags().Changed("yolo") || cmd.Flags().Changed("always-approve"), Sandbox: sandbox})
			if err != nil {
				return err
			}
			return app.RunACPStdio(cfg)
		},
	}
	serve := &cobra.Command{
		Use:   "serve",
		Short: "HTTP JSON-RPC ACP server",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{Home: home, CWD: cwd, Model: model, Yolo: yolo, YoloSet: cmd.Flags().Changed("yolo") || cmd.Flags().Changed("always-approve"), Sandbox: sandbox})
			if err != nil {
				return err
			}
			if bind == "" {
				bind = "127.0.0.1:2420"
			}
			fmt.Fprintf(os.Stderr, "sbuild ACP HTTP on %s\n", bind)
			return app.RunACPServe(cfg, bind, secret)
		},
	}
	for _, sub := range []*cobra.Command{stdio, serve} {
		sub.Flags().BoolVar(&yolo, "yolo", false, "auto-approve tools")
		sub.Flags().BoolVar(&yolo, "always-approve", false, "alias of --yolo")
		sub.Flags().StringVarP(&model, "model", "m", "", "model id")
		sub.Flags().StringVar(&cwd, "cwd", "", "project directory")
		sub.Flags().StringVar(&home, "home", "", "SBUILD_HOME")
		sub.Flags().StringVar(&sandbox, "sandbox", "", "sandbox profile")
	}
	serve.Flags().StringVar(&bind, "bind", "127.0.0.1:2420", "listen address")
	serve.Flags().StringVar(&secret, "secret", "", "Bearer token")
	c.AddCommand(stdio, serve)
	return c
}

func sessionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sessions",
		Short: "List recent sessions (dashboard)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(config.Flags{})
			if err != nil {
				return err
			}
			list, err := session.List(cfg.SessionsDir(), "")
			if err != nil {
				return err
			}
			if len(list) == 0 {
				fmt.Println("no sessions")
				return nil
			}
			for _, s := range list {
				fmt.Printf("%s\t%s\t%s\t%s\t%s\n", s.ID, s.ModTime.Format("2006-01-02 15:04"), s.Model, s.CWD, s.Preview)
			}
			return nil
		},
	}
}
