package webui

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/agent"
	"github.com/sanyachistiy7-cyber/sbuild/internal/app"
	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/setup"
)

//go:embed static/*
var static embed.FS

type server struct {
	mu  sync.Mutex
	cfg config.Config
	rt  *app.Runtime
}

func Run(cfg config.Config) error {
	s := &server{cfg: cfg}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := "http://" + ln.Addr().String() + "/"

	hs := &http.Server{Handler: s.handler()}
	go hs.Serve(ln)
	cmd, err := openWindow(addr, cfg.Home)
	if err != nil {
		_ = hs.Close()
		return fmt.Errorf("не удалось открыть окно: %w", err)
	}
	if cmd != nil {
		start := time.Now()
		_ = cmd.Wait()
		if time.Since(start) < 2*time.Second {
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, os.Interrupt)
			<-sig
		}
	}
	_ = hs.Close()
	s.mu.Lock()
	if s.rt != nil {
		s.rt.Close()
		s.rt = nil
	}
	s.mu.Unlock()
	return nil
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	root, err := fs.Sub(static, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServer(http.FS(root)))
	mux.HandleFunc("/api/state", s.state)
	mux.HandleFunc("/api/select", s.selectAI)
	mux.HandleFunc("/api/chat", s.chat)
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	})
	return mux
}

func (s *server) state(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, map[string]any{
		"providers": setup.Providers(),
		"current":   s.cfg.Model,
		"cwd":       s.cfg.CWD,
	})
}

func (s *server) selectAI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", 405)
		return
	}
	var body struct {
		ID     string `json:"id"`
		APIKey string `json:"api_key"`
		Model  string `json:"model"`
		Base   string `json:"base_url"`
		Yolo   bool   `json:"yolo"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	p, ok := setup.ByID(body.ID)
	if !ok {
		writeErr(w, 400, "unknown provider")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := setup.Apply(s.cfg, p, body.APIKey, body.Model, body.Base)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	cfg.Yolo = body.Yolo
	if s.rt != nil {
		s.rt.Close()
		s.rt = nil
	}
	rt, err := app.Bootstrap(cfg, false)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.cfg = cfg
	s.rt = rt
	writeJSON(w, map[string]any{"ok": true, "model": cfg.Model})
}

func (s *server) chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", 405)
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Message == "" {
		writeErr(w, 400, "message required")
		return
	}
	s.mu.Lock()
	rt := s.rt
	s.mu.Unlock()
	if rt == nil || rt.Agent == nil {
		writeErr(w, 409, "сначала нажми «Подключить и начать»")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "stream unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		fl.Flush()
	}
	err := rt.Agent.Run(r.Context(), body.Message, func(ev agent.Event) {
		switch ev.Kind {
		case agent.KindText:
			send(map[string]any{"type": "text", "text": ev.Text})
		case agent.KindToolStart, agent.KindToolEnd:
			send(map[string]any{"type": "tool", "tool": ev.Tool, "detail": ev.Detail, "ok": ev.OK})
		case agent.KindError:
			send(map[string]any{"type": "error", "text": ev.Text})
		}
	})
	if err != nil {
		send(map[string]any{"type": "error", "text": err.Error()})
	}
	send(map[string]any{"type": "done"})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

var _ = context.Background
