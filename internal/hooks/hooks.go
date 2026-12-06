package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

const (
	PreToolUse   = "PreToolUse"
	PostToolUse  = "PostToolUse"
	PostFail     = "PostToolUseFailure"
	Stop         = "Stop"
	SessionStart = "SessionStart"
)

type Handler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	URL     string `json:"url"`
	Timeout int    `json:"timeout"`
	Matcher string `json:"-"`
	Source  string `json:"-"`
}

type Group struct {
	Matcher string    `json:"matcher"`
	Hooks   []Handler `json:"hooks"`
}

type fileDoc struct {
	Hooks map[string][]Group `json:"hooks"`
}

type Set struct {
	CWD     string
	Session string
	byEvent map[string][]Handler
}

type Event struct {
	Name       string
	Tool       string
	Input      json.RawMessage
	Detail     string
	Output     string
	OK         bool
	Permission string
}

type Decision struct {
	Decision     string          `json:"decision"`
	Reason       string          `json:"reason"`
	UpdatedInput json.RawMessage `json:"updatedInput"`
	HookOut      *struct {
		UpdatedInput json.RawMessage `json:"updatedInput"`
	} `json:"hookSpecificOutput"`
}

func (d Decision) Deny() bool {
	s := strings.ToLower(d.Decision)
	return s == "deny" || s == "block"
}

func (d Decision) Input() json.RawMessage {
	if len(d.UpdatedInput) > 0 {
		return d.UpdatedInput
	}
	if d.HookOut != nil && len(d.HookOut.UpdatedInput) > 0 {
		return d.HookOut.UpdatedInput
	}
	return nil
}

func (s *Set) Add(event string, h Handler) {
	if s.byEvent == nil {
		s.byEvent = map[string][]Handler{}
	}
	s.byEvent[event] = append(s.byEvent[event], h)
}

func Load(cfg config.Config, extraDirs ...string) *Set {
	s := &Set{CWD: cfg.CWD, byEvent: map[string][]Handler{}}
	loadDir(s, cfg.HooksDir(), "user")
	loadDir(s, filepath.Join(cfg.CWD, ".sbuild", "hooks"), "project")
	for i, dir := range extraDirs {
		loadDir(s, dir, fmt.Sprintf("plugin-%d", i))
	}
	return s
}

func loadDir(s *Set, dir, source string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var doc fileDoc
		if json.Unmarshal(data, &doc) != nil {
			continue
		}
		for event, groups := range doc.Hooks {
			for _, g := range groups {
				for _, h := range g.Hooks {
					h.Matcher = g.Matcher
					h.Source = source + ":" + e.Name()
					s.byEvent[event] = append(s.byEvent[event], h)
				}
			}
		}
	}
}

func (s *Set) List() string {
	if s == nil || len(s.byEvent) == 0 {
		return "no hooks loaded"
	}
	var b strings.Builder
	for ev, hs := range s.byEvent {
		fmt.Fprintf(&b, "%s (%d)\n", ev, len(hs))
		for _, h := range hs {
			what := h.Command
			if what == "" {
				what = h.URL
			}
			fmt.Fprintf(&b, "  [%s] %s %s matcher=%q\n", h.Source, h.Type, what, h.Matcher)
		}
	}
	return b.String()
}

func (s *Set) Pre(ctx context.Context, tool string, input json.RawMessage, detail string) (json.RawMessage, error) {
	d := s.fire(ctx, Event{Name: PreToolUse, Tool: tool, Input: input, Detail: detail})
	if d.Deny() {
		reason := d.Reason
		if reason == "" {
			reason = "blocked by PreToolUse hook"
		}
		return input, fmt.Errorf("%s", reason)
	}
	if u := d.Input(); len(u) > 0 {
		return u, nil
	}
	return input, nil
}

func (s *Set) Post(ctx context.Context, tool string, input json.RawMessage, output string, ok bool) {
	name := PostToolUse
	if !ok {
		name = PostFail
	}
	_ = s.fire(ctx, Event{Name: name, Tool: tool, Input: input, Output: output, OK: ok})
}

func (s *Set) Stop(ctx context.Context) (block bool, reason string) {
	d := s.fire(ctx, Event{Name: Stop})
	if d.Deny() {
		reason := d.Reason
		if reason == "" {
			reason = "Stop hook requested more work"
		}
		return true, reason
	}
	return false, ""
}

func (s *Set) SessionStart(ctx context.Context) {
	_ = s.fire(ctx, Event{Name: SessionStart})
}

func (s *Set) fire(ctx context.Context, ev Event) Decision {
	if s == nil {
		return Decision{}
	}
	var last Decision
	for _, h := range s.byEvent[ev.Name] {
		if !match(h.Matcher, ev) {
			continue
		}
		d, err := runHandler(ctx, h, ev, s)
		if err != nil {
			continue
		}
		last = d
		if d.Deny() {
			return d
		}
		if u := d.Input(); len(u) > 0 {
			ev.Input = u
			last.UpdatedInput = u
		}
	}
	return last
}

func match(matcher string, ev Event) bool {
	if strings.TrimSpace(matcher) == "" {
		return true
	}
	if ev.Name == Stop || ev.Name == SessionStart {
		return true
	}
	names := []string{ev.Tool}
	names = append(names, aliases(ev.Tool)...)
	re, err := regexp.Compile("(?i)" + matcher)
	if err != nil {
		for _, n := range names {
			if strings.EqualFold(n, matcher) || strings.Contains(strings.ToLower(n), strings.ToLower(matcher)) {
				return true
			}
		}
		return false
	}
	for _, n := range names {
		if re.MatchString(n) {
			return true
		}
	}
	return false
}

func aliases(tool string) []string {
	switch tool {
	case "run_terminal_command":
		return []string{"Bash"}
	case "read_file":
		return []string{"Read"}
	case "write_file", "search_replace":
		return []string{"Write", "Edit"}
	case "grep":
		return []string{"Grep"}
	case "list_dir":
		return []string{"Glob", "ListDir"}
	case "web_search":
		return []string{"WebSearch"}
	case "spawn_subagent":
		return []string{"Task"}
	default:
		return nil
	}
}

func runHandler(ctx context.Context, h Handler, ev Event, s *Set) (Decision, error) {
	payload, _ := json.Marshal(map[string]any{
		"hookEventName":  ev.Name,
		"sessionId":      s.Session,
		"cwd":            s.CWD,
		"workspaceRoot":  s.CWD,
		"toolName":       ev.Tool,
		"toolInput":      jsonRawOrNil(ev.Input),
		"detail":         ev.Detail,
		"toolOutput":     ev.Output,
		"ok":             ev.OK,
		"timestamp":      time.Now().UTC().Format(time.RFC3339),
		"permissionMode": ev.Permission,
	})
	timeout := time.Duration(h.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
		if ev.Name == Stop {
			timeout = 30 * time.Second
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch strings.ToLower(h.Type) {
	case "http":
		return runHTTP(ctx, h.URL, payload)
	default:
		return runCommand(ctx, h.Command, payload, s.CWD)
	}
}

func jsonRawOrNil(r json.RawMessage) any {
	if len(r) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(r, &v) != nil {
		return string(r)
	}
	return v
}

func runCommand(ctx context.Context, command string, payload []byte, cwd string) (Decision, error) {
	if strings.TrimSpace(command) == "" {
		return Decision{}, fmt.Errorf("empty command")
	}
	name, prefix := config.DefaultShell()
	cmd := exec.CommandContext(ctx, name, append(prefix, command)...)
	cmd.Dir = cwd
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	d := parseDecision(stdout.Bytes(), stderr.String())
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 2 {
			if !d.Deny() {
				d.Decision = "deny"
				if d.Reason == "" {
					d.Reason = firstLine(stderr.String())
				}
			}
			return d, nil
		}
		return Decision{}, err
	}
	return d, nil
}

func runHTTP(ctx context.Context, rawURL string, payload []byte) (Decision, error) {
	if strings.TrimSpace(rawURL) == "" {
		return Decision{}, fmt.Errorf("empty url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(payload))
	if err != nil {
		return Decision{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Decision{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		return Decision{}, fmt.Errorf("hook http %d", resp.StatusCode)
	}
	return parseDecision(body, ""), nil
}

func parseDecision(stdout []byte, stderr string) Decision {
	var d Decision
	trim := bytes.TrimSpace(stdout)
	if len(trim) == 0 {
		return d
	}
	if json.Unmarshal(trim, &d) != nil {
		return d
	}
	if d.Reason == "" && d.Deny() {
		d.Reason = firstLine(stderr)
	}
	return d
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	if len(s) > 200 {
		return s[:200]
	}
	return s
}
