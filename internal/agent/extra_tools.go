package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/llm"
	"github.com/sanyachistiy7-cyber/sbuild/internal/tools"
	"github.com/sanyachistiy7-cyber/sbuild/internal/worktree"
)

type Asker interface {
	AskQuestion(ctx context.Context, question string, options []string) (string, error)
}

func (a *Agent) AttachExtraTools() {
	if a.Tools == nil {
		return
	}
	a.Tools.Add(&enterPlanTool{a: a})
	a.Tools.Add(&exitPlanTool{a: a})
	a.Tools.Add(&askTool{a: a})
	if a.Cfg.Subagents.Enabled && a.Depth == 0 {
		a.Tools.Add(&spawnTool{a: a})
		a.Tools.Add(&jobTool{a: a})
	}
}

func (a *Agent) PlanFile() string {
	if a.Session != nil {
		if p := a.Session.PlanPath(); p != "" {
			return p
		}
	}
	return filepath.Join(a.Cfg.CWD, ".sbuild", "plan.md")
}

func (a *Agent) planAllowed(name string, args json.RawMessage) error {
	if !a.PlanMode {
		return nil
	}
	switch name {
	case "write_file", "search_replace":
		path, _ := toolPath(args)
		if path == "" {
			return fmt.Errorf("plan mode: only %s may be edited", a.PlanFile())
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		if !filepath.IsAbs(path) {
			abs, _ = filepath.Abs(filepath.Join(a.Cfg.CWD, path))
		}
		want, _ := filepath.Abs(a.PlanFile())
		if !sameFile(abs, want) {
			return fmt.Errorf("plan mode: only %s may be edited (got %s)", a.PlanFile(), path)
		}
	}
	return nil
}

func sameFile(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

func toolPath(args json.RawMessage) (string, error) {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return "", err
	}
	p, _ := m["path"].(string)
	return p, nil
}

type enterPlanTool struct{ a *Agent }

func (t *enterPlanTool) Name() string   { return "enter_plan_mode" }
func (t *enterPlanTool) ReadOnly() bool { return false }
func (t *enterPlanTool) Description() string {
	return "Enter plan mode for ambiguous work. Only the plan file can be edited until exit_plan_mode."
}
func (t *enterPlanTool) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"reason": map[string]any{"type": "string"},
	}}
}
func (t *enterPlanTool) Exec(ctx context.Context, args json.RawMessage) tools.Result {
	t.a.PlanMode = true
	p := t.a.PlanFile()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		_ = os.WriteFile(p, []byte("# Plan\n\n"), 0o644)
	}
	return tools.Result{Content: fmt.Sprintf("plan mode on. write the plan to %s then call exit_plan_mode", p)}
}

type exitPlanTool struct{ a *Agent }

func (t *exitPlanTool) Name() string   { return "exit_plan_mode" }
func (t *exitPlanTool) ReadOnly() bool { return true }
func (t *exitPlanTool) Description() string {
	return "Leave plan mode and present the plan file for approval."
}
func (t *exitPlanTool) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}
func (t *exitPlanTool) Exec(ctx context.Context, args json.RawMessage) tools.Result {
	p := t.a.PlanFile()
	data, err := os.ReadFile(p)
	if err != nil {
		data = []byte("(no plan written yet)")
	}
	t.a.PlanMode = false
	if t.a.emitPlan != nil {
		t.a.emitPlan(string(data))
	}
	return tools.Result{Content: "plan mode off. plan:\n\n" + string(data)}
}

type askTool struct{ a *Agent }

func (t *askTool) Name() string   { return "ask_user_question" }
func (t *askTool) ReadOnly() bool { return true }
func (t *askTool) Description() string {
	return "Ask the user a multiple-choice question when a product or architecture decision is needed."
}
func (t *askTool) Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question": map[string]any{"type": "string"},
			"options":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
		"required": []string{"question", "options"},
	}
}
func (t *askTool) Exec(ctx context.Context, args json.RawMessage) tools.Result {
	var body struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
	}
	if err := json.Unmarshal(args, &body); err != nil {
		return tools.Result{Error: err}
	}
	if t.a.AskUser == nil {
		pick := "unspecified"
		if len(body.Options) > 0 {
			pick = body.Options[0]
		}
		return tools.Result{Content: fmt.Sprintf("user not available (headless). proceeding with: %s", pick)}
	}
	ans, err := t.a.AskUser.AskQuestion(ctx, body.Question, body.Options)
	if err != nil {
		return tools.Result{Error: err}
	}
	return tools.Result{Content: "user chose: " + ans}
}

type spawnTool struct{ a *Agent }

func (t *spawnTool) Name() string   { return "spawn_subagent" }
func (t *spawnTool) ReadOnly() bool { return true }
func (t *spawnTool) Description() string {
	return "Run a child agent with its own context. subagent_type: general-purpose, explore (no edits), or plan. isolation=worktree uses a git worktree. capability_mode: read-only, read-write, execute, all."
}
func (t *spawnTool) Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"prompt":          map[string]any{"type": "string"},
			"description":     map[string]any{"type": "string"},
			"subagent_type":   map[string]any{"type": "string", "enum": []string{"general-purpose", "explore", "plan"}},
			"isolation":       map[string]any{"type": "string", "enum": []string{"none", "worktree"}},
			"capability_mode": map[string]any{"type": "string", "enum": []string{"read-only", "read-write", "execute", "all"}},
			"cwd":             map[string]any{"type": "string"},
			"background":      map[string]any{"type": "boolean"},
		},
		"required": []string{"prompt"},
	}
}
func (t *spawnTool) Exec(ctx context.Context, args json.RawMessage) tools.Result {
	var body struct {
		Prompt         string `json:"prompt"`
		Description    string `json:"description"`
		SubagentType   string `json:"subagent_type"`
		Isolation      string `json:"isolation"`
		CapabilityMode string `json:"capability_mode"`
		CWD            string `json:"cwd"`
		Background     bool   `json:"background"`
	}
	if err := json.Unmarshal(args, &body); err != nil {
		return tools.Result{Error: err}
	}
	if strings.TrimSpace(body.Prompt) == "" {
		return tools.Result{Error: fmt.Errorf("empty prompt")}
	}
	if body.Isolation == "worktree" && strings.TrimSpace(body.CWD) != "" {
		return tools.Result{Error: fmt.Errorf("cwd and isolation=worktree are mutually exclusive")}
	}
	typ := body.SubagentType
	if typ == "" {
		typ = "general-purpose"
	}
	label := body.Description
	if label == "" {
		label = typ
	}
	child, cleanup, err := t.a.spawnChild(typ, body.Isolation, body.CWD, body.CapabilityMode)
	if err != nil {
		return tools.Result{Error: err}
	}
	run := func(runCtx context.Context) (string, error) {
		defer cleanup()
		var last strings.Builder
		err := child.Run(runCtx, body.Prompt, func(ev Event) {
			if ev.Kind == KindText {
				last.WriteString(ev.Text)
			}
		})
		out := strings.TrimSpace(last.String())
		if out == "" {
			out = lastAssistant(child.Messages)
		}
		if out == "" {
			out = "(subagent produced no text)"
		}
		return out, err
	}
	if body.Background {
		job := t.a.trackJob(label)
		go func() {
			out, err := run(context.WithoutCancel(ctx))
			t.a.finishJob(job.ID, out, err)
		}()
		return tools.Result{Content: fmt.Sprintf("subagent started id=%s (%s) cwd=%s. Use get_subagent_output to wait.", job.ID, label, child.Cfg.CWD)}
	}
	out, err := run(ctx)
	if err != nil {
		return tools.Result{Content: out, Error: err}
	}
	return tools.Result{Content: fmt.Sprintf("subagent [%s] finished cwd=%s:\n%s", label, child.Cfg.CWD, trim(out, 8000))}
}

type jobTool struct{ a *Agent }

func (t *jobTool) Name() string   { return "get_subagent_output" }
func (t *jobTool) ReadOnly() bool { return true }
func (t *jobTool) Description() string {
	return "Wait for a background subagent started with spawn_subagent. Pass its id."
}
func (t *jobTool) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"id": map[string]any{"type": "string"},
	}, "required": []string{"id"}}
}
func (t *jobTool) Exec(ctx context.Context, args json.RawMessage) tools.Result {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &body); err != nil {
		return tools.Result{Error: err}
	}
	job := t.a.getJob(body.ID)
	if job == nil {
		return tools.Result{Error: fmt.Errorf("unknown subagent %s", body.ID)}
	}
	select {
	case <-ctx.Done():
		return tools.Result{Error: ctx.Err()}
	case <-job.Done:
	}
	if job.Err != nil {
		return tools.Result{Content: job.Out, Error: job.Err}
	}
	return tools.Result{Content: job.Out}
}

func lastAssistant(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleAssistant && msgs[i].Content != "" {
			return msgs[i].Content
		}
	}
	return ""
}

func (a *Agent) spawnChild(typ, isolation, cwd, cap string) (*Agent, func(), error) {
	c := *a
	c.Messages = nil
	c.Session = nil
	c.Depth = a.Depth + 1
	c.PlanMode = typ == "plan"
	c.compacting = false
	c.emitPlan = nil
	c.jobs = nil
	cleanup := func() {}
	newCWD := strings.TrimSpace(cwd)
	if isolation == "worktree" {
		name := "sa-" + shortJobID()
		path, drop, err := worktree.Add(a.Cfg.CWD, name)
		if err != nil {
			return nil, nil, err
		}
		newCWD = path
		cleanup = func() { _ = drop() }
	}
	if newCWD != "" {
		abs, err := filepath.Abs(newCWD)
		if err == nil {
			newCWD = abs
		}
		c.Cfg.CWD = newCWD
		c.Tools = rebuildTools(a, c.Cfg, typ, cap)
	} else {
		c.Tools = filterTools(a.Tools, typ, cap)
	}
	c.AttachExtraTools()
	return &c, cleanup, nil
}

func rebuildTools(parent *Agent, cfg config.Config, typ, cap string) *tools.Registry {
	reg := tools.Default(cfg, &tools.TodoWrite{})
	if parent.Tools != nil {
		for _, spec := range parent.Tools.Specs() {
			if strings.Contains(spec.Name, "__") || spec.Name == "web_search" || spec.Name == "web_fetch" || spec.Name == "memory_search" || spec.Name == "memory_write" {
				if t, ok := parent.Tools.Get(spec.Name); ok {
					reg.Add(t)
				}
			}
		}
	}
	return filterTools(reg, typ, cap)
}

func filterTools(reg *tools.Registry, typ, cap string) *tools.Registry {
	out := tools.NewRegistry()
	if reg == nil {
		return out
	}
	cap = strings.ToLower(strings.TrimSpace(cap))
	for _, spec := range reg.Specs() {
		t, ok := reg.Get(spec.Name)
		if !ok {
			continue
		}
		switch spec.Name {
		case "spawn_subagent", "get_subagent_output":
			continue
		case "write_file", "search_replace":
			if typ == "explore" || cap == "read-only" {
				continue
			}
		case "run_terminal_command":
			if cap == "read-only" || cap == "read-write" {
				continue
			}
		}
		if cap == "read-only" && !t.ReadOnly() {
			continue
		}
		out.Add(t)
	}
	return out
}

func (a *Agent) trackJob(label string) *bgJob {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	if a.jobs == nil {
		a.jobs = map[string]*bgJob{}
	}
	id := shortJobID()
	j := &bgJob{ID: id, Label: label, Done: make(chan struct{})}
	a.jobs[id] = j
	return j
}

func (a *Agent) finishJob(id, out string, err error) {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	j := a.jobs[id]
	if j == nil {
		return
	}
	j.Out = out
	j.Err = err
	close(j.Done)
}

func (a *Agent) getJob(id string) *bgJob {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	if a.jobs == nil {
		return nil
	}
	return a.jobs[id]
}

func (a *Agent) JobsSummary() string {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	if len(a.jobs) == 0 {
		return "no background subagents"
	}
	var b strings.Builder
	for _, j := range a.jobs {
		state := "running"
		select {
		case <-j.Done:
			state = "done"
			if j.Err != nil {
				state = "error"
			}
		default:
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\n", j.ID, state, j.Label)
	}
	return b.String()
}

func shortJobID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
