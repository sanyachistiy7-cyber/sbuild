package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"

	"github.com/sanyachistiy7-cyber/sbuild/internal/agent"
	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/permissions"
	"github.com/sanyachistiy7-cyber/sbuild/internal/prompt"
	"github.com/sanyachistiy7-cyber/sbuild/internal/slash"
	"github.com/sanyachistiy7-cyber/sbuild/internal/theme"
)

type permAskMsg struct {
	Req   permissions.Request
	Reply chan permissions.Decision
}

type askQMsg struct {
	Question string
	Options  []string
	Reply    chan string
}

type agentEventMsg agent.Event
type agentDoneMsg struct{ err error }
type tickMsg time.Time

type Model struct {
	Cfg      config.Config
	Agent    *agent.Agent
	StartMsg string

	vp     viewport.Model
	ta     textarea.Model
	spin   spinner.Model
	width  int
	height int

	blocks  []block
	stream  *block
	running bool
	cancel  context.CancelFunc
	err     string
	status  string
	ready   bool

	perm    *permAskMsg
	permIdx int
	ask     *askQMsg
	askIdx  int
	send    func(tea.Msg)
	theme   theme.Theme
}

type block struct {
	kind  string
	title string
	body  string
}

func New(cfg config.Config, ag *agent.Agent, start string) *Model {
	ta := textarea.New()
	ta.Placeholder = "Ask S Build…  (/help)"
	ta.Prompt = "▎ "
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetHeight(3)
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.BlurredStyle.CursorLine = lipgloss.NewStyle()
	th := theme.Load(cfg.UI.Theme, cfg.Home)
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color(th.Accent))
	return &Model{
		Cfg:      cfg,
		Agent:    ag,
		StartMsg: start,
		ta:       ta,
		spin:     sp,
		status:   "ready",
		theme:    th,
	}
}

func (m *Model) SetSend(s func(tea.Msg)) { m.send = s }

func (m *Model) Ask(ctx context.Context, req permissions.Request) (permissions.Decision, error) {
	reply := make(chan permissions.Decision, 1)
	if m.send != nil {
		m.send(permAskMsg{Req: req, Reply: reply})
	}
	select {
	case <-ctx.Done():
		return permissions.Deny, ctx.Err()
	case d := <-reply:
		return d, nil
	}
}

func (m *Model) AskQuestion(ctx context.Context, question string, options []string) (string, error) {
	reply := make(chan string, 1)
	if m.send != nil {
		m.send(askQMsg{Question: question, Options: options, Reply: reply})
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case a := <-reply:
		return a, nil
	}
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{textarea.Blink, m.spin.Tick}
	if strings.TrimSpace(m.StartMsg) != "" {
		msg := m.StartMsg
		m.StartMsg = ""
		cmds = append(cmds, func() tea.Msg {
			return startPromptMsg(msg)
		})
	}
	return tea.Batch(cmds...)
}

type startPromptMsg string

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.layout()
		if !m.ready {
			m.ready = true
			m.ta.Focus()
			m.append(block{kind: "info", body: fmt.Sprintf("S Build  ·  %s  ·  %s", m.Cfg.Model, m.Cfg.CWD)})
			m.refresh()
		}
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case startPromptMsg:
		return m, m.submit(string(msg))
	case permAskMsg:
		m.perm = &msg
		m.permIdx = 0
		return m, nil
	case askQMsg:
		m.ask = &msg
		m.askIdx = 0
		return m, nil
	case agentEventMsg:
		m.applyEvent(agent.Event(msg))
		m.refresh()
		return m, nil
	case agentDoneMsg:
		m.running = false
		m.stream = nil
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		if msg.err != nil && m.err == "" {
			m.err = msg.err.Error()
			m.append(block{kind: "error", body: msg.err.Error()})
		}
		m.status = "ready"
		m.refresh()
		return m, nil
	case tea.KeyMsg:
		if m.perm != nil {
			return m.handlePerm(msg)
		}
		if m.ask != nil {
			return m.handleAsk(msg)
		}
		switch msg.Type {
		case tea.KeyCtrlC:
			if m.running {
				m.stopTurn()
				return m, nil
			}
			if m.ta.Value() != "" {
				m.ta.Reset()
				return m, nil
			}
			return m, tea.Quit
		case tea.KeyEsc:
			if m.running {
				m.stopTurn()
				return m, nil
			}
			m.ta.Reset()
			return m, nil
		case tea.KeyCtrlO:
			m.Agent.Gate.SetYolo(!m.Agent.Gate.IsYolo())
			m.status = yoloLabel(m.Agent.Gate.IsYolo())
			return m, nil
		case tea.KeyEnter:
			if msg.Alt {
				break
			}
			line := strings.TrimSpace(m.ta.Value())
			if line == "" || m.running {
				return m, nil
			}
			m.ta.Reset()
			return m, m.submit(line)
		}
	}
	var cmds []tea.Cmd
	if !m.running {
		var cmd tea.Cmd
		m.ta, cmd = m.ta.Update(msg)
		cmds = append(cmds, cmd)
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	cmds = append(cmds, cmd)
	return m, tea.Batch(cmds...)
}

func (m *Model) handlePerm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	opts := []permissions.Decision{permissions.AllowOnce, permissions.AllowAlways, permissions.Yolo, permissions.Deny}
	switch msg.String() {
	case "up", "k":
		if m.permIdx > 0 {
			m.permIdx--
		}
	case "down", "j":
		if m.permIdx < len(opts)-1 {
			m.permIdx++
		}
	case "enter", "y":
		d := opts[m.permIdx]
		m.finishPerm(d)
	case "n", "esc":
		m.finishPerm(permissions.Deny)
	case "1":
		m.finishPerm(permissions.AllowOnce)
	case "2":
		m.finishPerm(permissions.AllowAlways)
	case "3":
		m.finishPerm(permissions.Yolo)
	}
	return m, nil
}

func (m *Model) finishPerm(d permissions.Decision) {
	if m.perm != nil && m.perm.Reply != nil {
		m.perm.Reply <- d
	}
	m.perm = nil
}

func (m *Model) handleAsk(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.ask == nil {
		return m, nil
	}
	n := len(m.ask.Options)
	if n == 0 {
		m.finishAsk("")
		return m, nil
	}
	switch msg.String() {
	case "up", "k":
		if m.askIdx > 0 {
			m.askIdx--
		}
	case "down", "j":
		if m.askIdx < n-1 {
			m.askIdx++
		}
	case "enter":
		m.finishAsk(m.ask.Options[m.askIdx])
	case "esc":
		m.finishAsk("")
	default:
		if len(msg.String()) == 1 && msg.String()[0] >= '1' && int(msg.String()[0]-'1') < n {
			m.finishAsk(m.ask.Options[int(msg.String()[0]-'1')])
		}
	}
	return m, nil
}

func (m *Model) finishAsk(ans string) {
	if m.ask != nil && m.ask.Reply != nil {
		m.ask.Reply <- ans
	}
	m.ask = nil
}

func (m *Model) submit(line string) tea.Cmd {
	res := slash.Parse(line, m.Cfg, m.Agent.Skills)
	if res.Handled && res.Kind != slash.Skill {
		return m.applySlash(res)
	}
	if res.Kind == slash.Skill {
		if res.Arg != "" {
			line = res.Skill.Body + "\n\n" + res.Arg
		} else {
			line = res.Skill.Body
		}
		m.append(block{kind: "info", body: "skill: " + res.Skill.Name})
	}
	return m.startTurn(line)
}

func (m *Model) startTurn(line string) tea.Cmd {
	m.append(block{kind: "user", title: "you", body: line})
	m.stream = nil
	m.running = true
	m.err = ""
	m.status = "running"
	m.refresh()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	ag := m.Agent
	send := m.send
	return func() tea.Msg {
		err := ag.Run(ctx, line, func(ev agent.Event) {
			if send != nil {
				send(agentEventMsg(ev))
			}
		})
		return agentDoneMsg{err: err}
	}
}

func (m *Model) applySlash(res slash.Result) tea.Cmd {
	switch res.Kind {
	case slash.Help, slash.Unknown:
		m.append(block{kind: "info", body: res.Info})
	case slash.Model:
		if res.Arg == "" {
			m.append(block{kind: "info", body: res.Info})
			break
		}
		if _, ok := m.Cfg.ModelDefs[res.Arg]; !ok {
			m.append(block{kind: "error", body: "unknown model " + res.Arg})
			break
		}
		m.Cfg.Model = res.Arg
		m.Agent.Cfg.Model = res.Arg
		m.append(block{kind: "info", body: "model → " + res.Arg})
	case slash.Yolo:
		m.Agent.Gate.SetYolo(!m.Agent.Gate.IsYolo())
		m.append(block{kind: "info", body: "permissions: " + yoloLabel(m.Agent.Gate.IsYolo())})
	case slash.New:
		m.blocks = nil
		m.Agent.Messages = nil
		m.append(block{kind: "info", body: "new session"})
	case slash.Compact:
		text, err := m.Agent.Compact(context.Background(), res.Arg)
		if err != nil {
			m.append(block{kind: "error", body: err.Error()})
			break
		}
		m.append(block{kind: "info", body: "compacted: " + trimUI(text, 400)})
	case slash.Theme:
		if res.Arg == "" {
			cur := m.theme.Name
			m.append(block{kind: "info", body: "theme: " + cur + "  (night, day, tokyo, rosepine)\n/theme <name> or /theme to cycle — persist with [ui] theme in config.toml"})
			next := theme.Next(cur)
			m.applyTheme(next)
			m.append(block{kind: "info", body: "theme → " + m.theme.Name})
			break
		}
		m.applyTheme(res.Arg)
		m.append(block{kind: "info", body: "theme → " + m.theme.Name})
	case slash.Plan:
		m.Agent.PlanMode = true
		m.append(block{kind: "info", body: "plan mode on · " + m.Agent.PlanFile()})
		if res.Arg != "" {
			return m.startTurn(res.Arg)
		}
	case slash.Memory:
		arg := strings.ToLower(res.Arg)
		switch arg {
		case "on", "1", "true":
			if m.Agent.Memory != nil {
				m.Agent.Memory.Enabled = true
			}
			m.append(block{kind: "info", body: "memory on"})
		case "off", "0", "false":
			if m.Agent.Memory != nil {
				m.Agent.Memory.Enabled = false
			}
			m.append(block{kind: "info", body: "memory off"})
		default:
			body := "memory disabled"
			if m.Agent.Memory != nil && m.Agent.Memory.Enabled {
				body = m.Agent.Memory.PromptBlock()
				if body == "" {
					body = "memory on (empty). Use memory_write to save notes."
				}
			}
			m.append(block{kind: "info", body: body})
		}
	case slash.Hooks:
		info := "no hooks"
		if m.Agent.Hooks != nil {
			info = m.Agent.Hooks.List()
		}
		m.append(block{kind: "info", body: info})
	case slash.Dashboard:
		body := res.Info
		if m.Agent != nil {
			body = body + "\nSubagents:\n" + m.Agent.JobsSummary()
		}
		m.append(block{kind: "info", body: body})
	case slash.Setup:
		m.append(block{kind: "info", body: res.Info})
	case slash.Session:
		id := "-"
		if m.Agent.Session != nil {
			id = m.Agent.Session.ID
		}
		m.append(block{kind: "info", body: fmt.Sprintf("id=%s  model=%s  cwd=%s  yolo=%v", id, m.Cfg.Model, m.Cfg.CWD, m.Agent.Gate.IsYolo())})
	case slash.Context:
		n := 0
		for _, msg := range m.Agent.Messages {
			n += prompt.EstimateTokens(msg.Content)
		}
		m.append(block{kind: "info", body: fmt.Sprintf("~%d tokens in conversation (rough)", n)})
	case slash.Resume:
		m.append(block{kind: "info", body: "use sbuild --resume <id> or sbuild -c from the shell to load another session"})
	case slash.Quit:
		return tea.Quit
	}
	m.refresh()
	return nil
}

func (m *Model) applyEvent(ev agent.Event) {
	switch ev.Kind {
	case agent.KindText:
		if m.stream == nil {
			b := block{kind: "assistant", title: "sbuild"}
			m.blocks = append(m.blocks, b)
			m.stream = &m.blocks[len(m.blocks)-1]
		}
		m.stream.body += ev.Text
	case agent.KindThinking:
		if !m.Cfg.UI.ShowThinking {
			break
		}
		if len(m.blocks) > 0 && m.blocks[len(m.blocks)-1].kind == "think" {
			m.blocks[len(m.blocks)-1].body += ev.Text
		} else {
			m.append(block{kind: "think", body: ev.Text})
		}
	case agent.KindToolStart:
		m.stream = nil
		m.append(block{kind: "tool", title: ev.Tool, body: ev.Detail})
	case agent.KindToolEnd:
		if ev.Detail != "" {
			m.append(block{kind: "toolout", title: ev.Tool, body: ev.Detail})
		}
	case agent.KindError:
		m.err = ev.Text
		m.append(block{kind: "error", body: ev.Text})
	case agent.KindStatus:
		m.status = ev.Text
		m.append(block{kind: "info", body: ev.Text})
	case agent.KindPlan:
		m.append(block{kind: "plan", title: "plan", body: ev.Text})
	}
}

func (m *Model) stopTurn() {
	if m.cancel != nil {
		m.cancel()
	}
	m.running = false
	m.status = "cancelled"
	m.append(block{kind: "info", body: "cancelled"})
	m.refresh()
}

func (m *Model) append(b block) {
	m.blocks = append(m.blocks, b)
}

func (m *Model) layout() {
	if m.width < 20 {
		m.width = 20
	}
	if m.height < 10 {
		m.height = 10
	}
	m.ta.SetWidth(m.width - 2)
	m.ta.SetHeight(3)
	h := m.height - 5
	if h < 3 {
		h = 3
	}
	m.vp.Width = m.width
	m.vp.Height = h
}

func (m *Model) refresh() {
	var b strings.Builder
	for i, bl := range m.blocks {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(m.renderBlock(bl))
	}
	m.vp.SetContent(b.String())
	m.vp.GotoBottom()
}

func (m *Model) renderBlock(bl block) string {
	w := m.width - 2
	if w < 20 {
		w = 20
	}
	switch bl.kind {
	case "user":
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.User)).Bold(true)
		return style.Render("you") + "\n" + wrap(bl.body, w)
	case "assistant":
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Assistant)).Bold(true)
		body := bl.body
		if md := markdown(body, w); md != "" {
			body = md
		}
		return style.Render("sbuild") + "\n" + body
	case "tool":
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Tool))
		return style.Render("▸ "+bl.title+" ") + bl.body
	case "toolout":
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Muted))
		return style.Render(wrap(bl.body, w))
	case "error":
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Error))
		return style.Render("error: " + bl.body)
	case "think":
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Muted)).Italic(true)
		return style.Render(bl.body)
	case "plan":
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Accent)).Bold(true)
		body := bl.body
		if md := markdown(body, w); md != "" {
			body = md
		}
		return style.Render("plan") + "\n" + body
	default:
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Muted))
		return style.Render(bl.body)
	}
}

func (m *Model) View() string {
	if m.width == 0 {
		return "starting…"
	}
	status := m.statusLine()
	perm := ""
	if m.perm != nil {
		perm = m.permView() + "\n"
	}
	if m.ask != nil {
		perm = m.askView() + "\n"
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		m.vp.View(),
		perm+m.ta.View(),
		status,
	)
}

func (m *Model) statusLine() string {
	mode := "ask"
	if m.Agent.Gate.IsYolo() {
		mode = "yolo"
	}
	if m.Agent.PlanMode {
		mode = "plan"
	}
	left := fmt.Sprintf(" %s  %s  %s", m.Cfg.Model, mode, shortPath(m.Cfg.CWD))
	right := m.status
	if m.running {
		right = m.spin.View() + " " + right
	}
	pad := m.width - lipgloss.Width(left) - lipgloss.Width(right) - 1
	if pad < 1 {
		pad = 1
	}
	bar := left + strings.Repeat(" ", pad) + right + " "
	return lipgloss.NewStyle().Background(lipgloss.Color(m.theme.StatusBg)).Foreground(lipgloss.Color(m.theme.StatusFg)).Width(m.width).Render(bar)
}

func (m *Model) applyTheme(name string) {
	m.theme = theme.Load(name, m.Cfg.Home)
	m.Cfg.UI.Theme = m.theme.Name
	m.spin.Style = lipgloss.NewStyle().Foreground(lipgloss.Color(m.theme.Accent))
}

func trimUI(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func (m *Model) permView() string {
	labels := []string{"Allow once", "Always this action", "Yolo (always approve)", "Deny"}
	var b strings.Builder
	fmt.Fprintf(&b, "Allow %s?\n  %s\n", m.perm.Req.Tool, m.perm.Req.Detail)
	for i, l := range labels {
		mark := "  "
		if i == m.permIdx {
			mark = "→ "
		}
		b.WriteString(mark + l + "\n")
	}
	b.WriteString("↑↓ enter  ·  1/2/3  ·  n deny")
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).Render(b.String())
}

func (m *Model) askView() string {
	if m.ask == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", m.ask.Question)
	for i, o := range m.ask.Options {
		mark := "  "
		if i == m.askIdx {
			mark = "→ "
		}
		fmt.Fprintf(&b, "%s%d. %s\n", mark, i+1, o)
	}
	b.WriteString("↑↓ enter  ·  1-9")
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).Render(b.String())
}

func yoloLabel(v bool) string {
	if v {
		return "yolo"
	}
	return "ask"
}

func wrap(s string, w int) string {
	if w <= 0 {
		return s
	}
	return lipgloss.NewStyle().Width(w).Render(s)
}

func markdown(s string, w int) string {
	r, err := glamour.NewTermRenderer(glamour.WithAutoStyle(), glamour.WithWordWrap(w))
	if err != nil {
		return ""
	}
	out, err := r.Render(s)
	if err != nil {
		return ""
	}
	return strings.TrimRight(out, "\n")
}

func shortPath(p string) string {
	h, err := filepath.Abs(p)
	if err == nil {
		p = h
	}
	if home, err := filepath.Abs(filepath.Dir(p)); err == nil {
		_ = home
	}
	if len(p) > 48 {
		return "…" + p[len(p)-47:]
	}
	return p
}

func Run(cfg config.Config, ag *agent.Agent, start string) error {
	m := New(cfg, ag, start)
	ag.Gate.AskFn = m
	ag.AskUser = m
	p := tea.NewProgram(m, tea.WithAltScreen())
	m.SetSend(p.Send)
	_, err := p.Run()
	return err
}
