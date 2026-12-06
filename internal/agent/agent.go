package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/hooks"
	"github.com/sanyachistiy7-cyber/sbuild/internal/llm"
	"github.com/sanyachistiy7-cyber/sbuild/internal/memory"
	"github.com/sanyachistiy7-cyber/sbuild/internal/permissions"
	"github.com/sanyachistiy7-cyber/sbuild/internal/prompt"
	"github.com/sanyachistiy7-cyber/sbuild/internal/session"
	"github.com/sanyachistiy7-cyber/sbuild/internal/skills"
	"github.com/sanyachistiy7-cyber/sbuild/internal/tools"
)

type EventKind string

const (
	KindText      EventKind = "text"
	KindThinking  EventKind = "thinking"
	KindToolStart EventKind = "tool_start"
	KindToolEnd   EventKind = "tool_end"
	KindError     EventKind = "error"
	KindDone      EventKind = "done"
	KindStatus    EventKind = "status"
	KindPlan      EventKind = "plan"
)

type Event struct {
	Kind   EventKind
	Text   string
	Tool   string
	Detail string
	OK     bool
	Usage  *llm.Usage
}

type Handler func(Event)

type Agent struct {
	Cfg        config.Config
	Provider   llm.Provider
	Tools      *tools.Registry
	Gate       *permissions.Gate
	Session    *session.Session
	Skills     []skills.Skill
	Messages   []llm.Message
	Hooks      *hooks.Set
	Memory     *memory.Store
	AskUser    Asker
	PlanMode   bool
	Depth      int
	compacting bool
	emitPlan   func(string)
	jobsMu     sync.Mutex
	jobs       map[string]*bgJob
}

type bgJob struct {
	ID    string
	Label string
	Out   string
	Err   error
	Done  chan struct{}
}

func (a *Agent) Run(ctx context.Context, user string, h Handler) error {
	if h == nil {
		h = func(Event) {}
	}
	emit := func(e Event) {
		h(e)
	}
	matched := skills.Match(a.Skills, user)
	var notes []string
	if a.Memory != nil {
		notes = append(notes, a.Memory.PromptBlock())
	}
	if a.PlanMode {
		notes = append(notes, "PLAN MODE is active. Explore with read/search tools. The only file you may edit is "+a.PlanFile()+". Write a concrete plan there, then call exit_plan_mode.")
	}
	sys := prompt.System(a.Cfg.CWD, "", a.Skills, matched, notes...)
	if len(a.Messages) == 0 {
		a.Messages = []llm.Message{{Role: llm.RoleSystem, Content: sys}}
	} else {
		a.Messages[0] = llm.Message{Role: llm.RoleSystem, Content: sys}
	}
	userMsg := llm.Message{Role: llm.RoleUser, Content: user}
	a.Messages = append(a.Messages, userMsg)
	if a.Session != nil {
		_ = a.Session.AppendMessage(userMsg)
	}

	model, err := a.Cfg.SelectedModel()
	if err != nil {
		emit(Event{Kind: KindError, Text: err.Error()})
		return err
	}
	specs := a.Tools.Specs()
	maxSteps := a.Cfg.Session.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 40
	}

	stopBlocks := 0
	for step := 0; step < maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		a.compactIfNeeded(ctx, model.ContextWindow, emit)
		req := llm.Request{
			Model:        model.Model,
			Messages:     a.Messages,
			Tools:        specs,
			Temperature:  model.Temperature,
			TopP:         model.TopP,
			MaxTokens:    model.MaxTokens,
			ExtraHeaders: model.ExtraHeaders,
			QueryParams:  model.QueryParams,
		}
		ch, err := a.Provider.Stream(ctx, req)
		if err != nil {
			emit(Event{Kind: KindError, Text: err.Error()})
			return err
		}
		var text strings.Builder
		var thinking strings.Builder
		var calls []llm.ToolCall
		var usage *llm.Usage
		for ev := range ch {
			switch ev.Type {
			case llm.EventTextDelta:
				text.WriteString(ev.Text)
				emit(Event{Kind: KindText, Text: ev.Text})
			case llm.EventThinkingDelta:
				thinking.WriteString(ev.Text)
				emit(Event{Kind: KindThinking, Text: ev.Text})
			case llm.EventToolCall:
				if ev.ToolCall != nil {
					calls = append(calls, *ev.ToolCall)
				}
			case llm.EventUsage:
				usage = ev.Usage
			case llm.EventError:
				if ev.Err != nil {
					emit(Event{Kind: KindError, Text: ev.Err.Error()})
					return ev.Err
				}
			}
		}
		asst := llm.Message{Role: llm.RoleAssistant, Content: text.String(), ToolCalls: calls}
		a.Messages = append(a.Messages, asst)
		if a.Session != nil {
			_ = a.Session.AppendMessage(asst)
		}
		if len(calls) == 0 {
			if a.Hooks != nil && stopBlocks < 3 {
				if block, reason := a.Hooks.Stop(ctx); block {
					stopBlocks++
					msg := llm.Message{Role: llm.RoleUser, Content: "A Stop hook blocked completion and asked you to continue: " + reason}
					a.Messages = append(a.Messages, msg)
					emit(Event{Kind: KindStatus, Text: "stop hook: " + reason})
					continue
				}
			}
			emit(Event{Kind: KindDone, Usage: usage})
			return nil
		}
		for _, call := range calls {
			tool, ok := a.Tools.Get(call.Name)
			readOnly := true
			if ok {
				readOnly = tool.ReadOnly()
			}
			args := json.RawMessage(call.Arguments)
			detail := summarizeArgs(call.Name, string(args))
			emit(Event{Kind: KindToolStart, Tool: call.Name, Detail: detail})
			if a.Hooks != nil {
				rewritten, err := a.Hooks.Pre(ctx, call.Name, args, detail)
				if err != nil {
					a.toolResult(call, "hook denied: "+err.Error(), false, emit)
					continue
				}
				if len(rewritten) > 0 {
					args = rewritten
				}
			}
			if err := a.planAllowed(call.Name, args); err != nil {
				a.toolResult(call, err.Error(), false, emit)
				continue
			}
			dec, err := a.Gate.Check(ctx, call.Name, detail, readOnly)
			if err != nil || !dec.Allowed() {
				msg := "permission denied"
				if err != nil {
					msg = err.Error()
				}
				a.toolResult(call, msg, false, emit)
				continue
			}
			res := a.Tools.Exec(ctx, call.Name, args)
			content := res.Content
			okRes := res.Error == nil
			if res.Error != nil {
				if content != "" {
					content = content + "\nERROR: " + res.Error.Error()
				} else {
					content = "ERROR: " + res.Error.Error()
				}
			}
			if content == "" {
				content = "(empty)"
			}
			if a.Hooks != nil {
				a.Hooks.Post(ctx, call.Name, args, content, okRes)
			}
			if call.Name == "exit_plan_mode" {
				emit(Event{Kind: KindPlan, Text: content})
			}
			a.toolResult(call, content, okRes, emit)
		}
	}
	err = fmt.Errorf("hit max steps (%d)", maxSteps)
	emit(Event{Kind: KindError, Text: err.Error()})
	return err
}

func (a *Agent) estimateTokens() int {
	n := 0
	for _, m := range a.Messages {
		n += prompt.EstimateTokens(m.Content)
		for _, tc := range m.ToolCalls {
			n += prompt.EstimateTokens(tc.Arguments)
		}
	}
	return n
}

func (a *Agent) shrinkToolResults() int {
	dropped := 0
	for i := 1; i < len(a.Messages); i++ {
		if a.Messages[i].Role == llm.RoleTool && len(a.Messages[i].Content) > 80 {
			a.Messages[i].Content = "[compacted tool result]"
			dropped++
		}
	}
	return dropped
}

func (a *Agent) compactIfNeeded(ctx context.Context, window int, emit Handler) {
	if window <= 0 {
		window = config.DefaultContextWindow
	}
	pct := a.Cfg.Session.AutoCompactPercent
	if pct <= 0 {
		pct = 85
	}
	budget := window * pct / 100
	if a.estimateTokens() < budget {
		return
	}
	dropped := a.shrinkToolResults()
	if dropped > 0 && a.estimateTokens() < budget {
		return
	}
	if a.estimateTokens() < budget || a.compacting {
		return
	}
	emit(Event{Kind: KindStatus, Text: "compacting conversation"})
	_, _ = a.Compact(ctx, "")
}

func (a *Agent) Compact(ctx context.Context, note string) (string, error) {
	dropped := a.shrinkToolResults()
	if a.Provider == nil || len(a.Messages) < 5 {
		return fmt.Sprintf("compacted %d tool results", dropped), nil
	}
	keep := 2
	if len(a.Messages) <= keep+1 {
		return fmt.Sprintf("compacted %d tool results", dropped), nil
	}
	a.compacting = true
	defer func() { a.compacting = false }()

	model, err := a.Cfg.SelectedModel()
	if err != nil {
		return "", err
	}
	compactModel := model.Model
	if a.Cfg.Session.CompactModel != "" {
		compactModel = a.Cfg.Session.CompactModel
		if def, ok := a.Cfg.ModelDefs[a.Cfg.Session.CompactModel]; ok && def.Model != "" {
			compactModel = def.Model
		}
	}
	head := a.Messages[0]
	tail := append([]llm.Message{}, a.Messages[len(a.Messages)-keep:]...)
	middle := a.Messages[1 : len(a.Messages)-keep]
	var dump strings.Builder
	for _, m := range middle {
		fmt.Fprintf(&dump, "%s: %s\n", m.Role, trim(m.Content, 800))
	}
	user := "Summarize this coding-agent conversation for later turns. Keep file paths, decisions, remaining work, and important facts. Drop chatter and raw dumps.\n"
	if note != "" {
		user += "Keep in mind: " + note + "\n"
	}
	user += "\n" + dump.String()
	maxTok := 1024
	text, _, _, err := llm.Collect(ctx, a.Provider, llm.Request{
		Model: compactModel,
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "You write compact conversation briefings."},
			{Role: llm.RoleUser, Content: user},
		},
		MaxTokens: &maxTok,
	})
	if err != nil {
		return fmt.Sprintf("compacted %d tool results (summary failed: %v)", dropped, err), nil
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Sprintf("compacted %d tool results", dropped), nil
	}
	brief := llm.Message{Role: llm.RoleUser, Content: "Conversation briefing (compacted):\n" + text}
	a.Messages = append([]llm.Message{head, brief}, tail...)
	if a.Session != nil {
		_ = a.Session.AppendMessage(brief)
	}
	return text, nil
}

func (a *Agent) toolResult(call llm.ToolCall, content string, ok bool, emit Handler) {
	resMsg := llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Name: call.Name, Content: content}
	a.Messages = append(a.Messages, resMsg)
	if a.Session != nil {
		_ = a.Session.AppendMessage(resMsg)
	}
	emit(Event{Kind: KindToolEnd, Tool: call.Name, Detail: trim(content, 400), OK: ok})
}

func summarizeArgs(name, args string) string {
	var m map[string]any
	if json.Unmarshal([]byte(args), &m) != nil {
		return name + " " + trim(args, 120)
	}
	switch name {
	case "read_file", "write_file", "search_replace", "list_dir":
		if p, ok := m["path"].(string); ok {
			return p
		}
	case "run_terminal_command":
		if c, ok := m["command"].(string); ok {
			return c
		}
	case "grep":
		if p, ok := m["pattern"].(string); ok {
			return p
		}
	case "web_search":
		if p, ok := m["query"].(string); ok {
			return p
		}
	case "web_fetch":
		if p, ok := m["url"].(string); ok {
			return p
		}
	case "spawn_subagent":
		if p, ok := m["description"].(string); ok && p != "" {
			return p
		}
		if p, ok := m["prompt"].(string); ok {
			return trim(p, 80)
		}
	case "memory_search":
		if p, ok := m["query"].(string); ok {
			return p
		}
	}
	return trim(args, 120)
}

func trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
