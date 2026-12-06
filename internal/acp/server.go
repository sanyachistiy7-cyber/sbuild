package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/version"
)

type Event struct {
	Kind   string
	Text   string
	Tool   string
	Detail string
	OK     bool
}

type Handle struct {
	ID    string
	CWD   string
	Run   func(ctx context.Context, prompt string, h func(Event)) error
	Close func()
}

type Factory func(cfg config.Config) (*Handle, error)

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcRes struct {
	JSONRPC string  `json:"jsonrpc"`
	ID      any     `json:"id,omitempty"`
	Result  any     `json:"result,omitempty"`
	Error   *rpcErr `json:"error,omitempty"`
	Method  string  `json:"method,omitempty"`
	Params  any     `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type Server struct {
	base config.Config
	boot Factory
	mu   sync.Mutex
	live map[string]*Handle
	canc map[string]context.CancelFunc
	out  func(rpcRes)
}

func New(cfg config.Config, boot Factory) *Server {
	return &Server{base: cfg, boot: boot, live: map[string]*Handle{}, canc: map[string]context.CancelFunc{}}
}

func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.canc {
		c()
	}
	for _, h := range s.live {
		if h.Close != nil {
			h.Close()
		}
	}
}

func ServeStdio(cfg config.Config, boot Factory, in io.Reader, out io.Writer) error {
	s := New(cfg, boot)
	defer s.Close()
	enc := json.NewEncoder(out)
	s.out = func(res rpcRes) {
		res.JSONRPC = "2.0"
		_ = enc.Encode(res)
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcReq
		if json.Unmarshal([]byte(line), &req) != nil || req.Method == "" {
			continue
		}
		res := s.handle(req)
		if req.ID != nil {
			s.out(res)
		}
	}
	return sc.Err()
}

func ServeHTTP(cfg config.Config, boot Factory, addr, secret string) error {
	s := New(cfg, boot)
	defer s.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if secret != "" && r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "POST JSON-RPC", http.StatusMethodNotAllowed)
			return
		}
		var req rpcReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		res := s.handle(req)
		res.JSONRPC = "2.0"
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
	return http.ListenAndServe(addr, mux)
}

func (s *Server) handle(req rpcReq) rpcRes {
	res := rpcRes{ID: req.ID}
	switch req.Method {
	case "initialize":
		res.Result = map[string]any{
			"protocolVersion": 1,
			"agentCapabilities": map[string]any{
				"loadSession": true,
				"promptCapabilities": map[string]any{
					"image": false, "audio": false, "embeddedContext": false,
				},
			},
			"agentInfo": map[string]any{
				"name": "sbuild", "title": "S Build", "version": version.Version,
			},
			"authMethods": []any{},
		}
	case "session/new":
		id, err := s.newSession(req.Params)
		if err != nil {
			res.Error = &rpcErr{Code: -32000, Message: err.Error()}
		} else {
			res.Result = map[string]any{"sessionId": id}
		}
	case "session/load", "session/resume":
		id, err := s.loadSession(req.Params)
		if err != nil {
			res.Error = &rpcErr{Code: -32000, Message: err.Error()}
		} else {
			res.Result = map[string]any{"sessionId": id}
		}
	case "session/prompt":
		if err := s.prompt(req.Params); err != nil {
			res.Error = &rpcErr{Code: -32000, Message: err.Error()}
		} else {
			res.Result = map[string]any{"stopReason": "end_turn"}
		}
	case "session/cancel":
		s.cancel(req.Params)
		res.Result = map[string]any{}
	case "session/list":
		res.Result = s.list()
	default:
		res.Error = &rpcErr{Code: -32601, Message: "method not found: " + req.Method}
	}
	return res
}

func (s *Server) bootCfg(cfg config.Config) (*Handle, error) {
	if s.boot == nil {
		return nil, fmt.Errorf("no session factory")
	}
	return s.boot(cfg)
}

func (s *Server) newSession(raw json.RawMessage) (string, error) {
	var p struct {
		CWD  string `json:"cwd"`
		Meta struct {
			Yolo bool `json:"yoloMode"`
		} `json:"_meta"`
	}
	_ = json.Unmarshal(raw, &p)
	cfg := s.base
	if p.CWD != "" {
		cfg.CWD = p.CWD
	}
	if p.Meta.Yolo {
		cfg.Yolo = true
	}
	cfg.Continue = false
	cfg.Resume = ""
	h, err := s.bootCfg(cfg)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.live[h.ID] = h
	s.mu.Unlock()
	return h.ID, nil
}

func (s *Server) loadSession(raw json.RawMessage) (string, error) {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.SessionID == "" {
		return "", fmt.Errorf("sessionId required")
	}
	cfg := s.base
	cfg.Resume = p.SessionID
	cfg.Continue = false
	h, err := s.bootCfg(cfg)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.live[h.ID] = h
	s.mu.Unlock()
	return h.ID, nil
}

func (s *Server) prompt(raw json.RawMessage) error {
	var p struct {
		SessionID string `json:"sessionId"`
		Prompt    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"prompt"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	var b strings.Builder
	for _, c := range p.Prompt {
		if c.Type == "text" || c.Type == "" {
			b.WriteString(c.Text)
		}
	}
	text := strings.TrimSpace(b.String())
	if text == "" {
		return fmt.Errorf("empty prompt")
	}
	s.mu.Lock()
	h := s.live[p.SessionID]
	s.mu.Unlock()
	if h == nil || h.Run == nil {
		return fmt.Errorf("unknown session %s", p.SessionID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.canc[p.SessionID] = cancel
	s.mu.Unlock()
	defer cancel()
	sid := p.SessionID
	return h.Run(ctx, text, func(ev Event) {
		if s.out == nil {
			return
		}
		switch ev.Kind {
		case "text":
			s.out(rpcRes{Method: "session/update", Params: map[string]any{
				"sessionId": sid,
				"update": map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": ev.Text},
				},
			}})
		case "thinking":
			s.out(rpcRes{Method: "session/update", Params: map[string]any{
				"sessionId": sid,
				"update": map[string]any{
					"sessionUpdate": "agent_thought_chunk",
					"content":       map[string]any{"type": "text", "text": ev.Text},
				},
			}})
		case "tool_start":
			s.out(rpcRes{Method: "session/update", Params: map[string]any{
				"sessionId": sid,
				"update": map[string]any{
					"sessionUpdate": "tool_call",
					"title":         ev.Tool,
					"status":        "in_progress",
					"rawInput":      ev.Detail,
				},
			}})
		case "tool_end":
			status := "completed"
			if !ev.OK {
				status = "failed"
			}
			s.out(rpcRes{Method: "session/update", Params: map[string]any{
				"sessionId": sid,
				"update": map[string]any{
					"sessionUpdate": "tool_call_update",
					"status":        status,
					"content":       ev.Detail,
				},
			}})
		}
	})
}

func (s *Server) cancel(raw json.RawMessage) {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(raw, &p)
	s.mu.Lock()
	if c := s.canc[p.SessionID]; c != nil {
		c()
	}
	s.mu.Unlock()
}

func (s *Server) list() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sessions []map[string]any
	for id, h := range s.live {
		sessions = append(sessions, map[string]any{"sessionId": id, "cwd": h.CWD})
	}
	return map[string]any{"sessions": sessions}
}
