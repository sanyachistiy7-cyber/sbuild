package session

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sanyachistiy7-cyber/sbuild/internal/llm"
)

type Record struct {
	Type    string       `json:"type"`
	Time    time.Time    `json:"time"`
	CWD     string       `json:"cwd,omitempty"`
	Model   string       `json:"model,omitempty"`
	Text    string       `json:"text,omitempty"`
	Message *llm.Message `json:"message,omitempty"`
}

type Session struct {
	ID      string
	Path    string
	CWD     string
	Model   string
	Created time.Time
	mu      sync.Mutex
	f       *os.File
}

func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func Create(dir, cwd, model string) (*Session, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	id := NewID()
	path := filepath.Join(dir, id+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	s := &Session{ID: id, Path: path, CWD: cwd, Model: model, Created: time.Now(), f: f}
	_ = s.Append(Record{Type: "meta", Time: s.Created, CWD: cwd, Model: model})
	return s, nil
}

func Open(path string) (*Session, []llm.Message, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, err
	}
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	s := &Session{ID: id, Path: path, f: f}
	msgs, err := s.replay()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return s, msgs, nil
}

func (s *Session) replay() ([]llm.Message, error) {
	rf, err := os.Open(s.Path)
	if err != nil {
		return nil, err
	}
	defer rf.Close()
	sc := bufio.NewScanner(rf)
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	var msgs []llm.Message
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		switch rec.Type {
		case "meta":
			if rec.CWD != "" {
				s.CWD = rec.CWD
			}
			if rec.Model != "" {
				s.Model = rec.Model
			}
			s.Created = rec.Time
		case "message":
			if rec.Message != nil {
				msgs = append(msgs, *rec.Message)
			}
		}
	}
	return msgs, sc.Err()
}

func (s *Session) Append(rec Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec.Time.IsZero() {
		rec.Time = time.Now()
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.f.Write(append(b, '\n'))
	return err
}

func (s *Session) AppendMessage(m llm.Message) error {
	cp := m
	return s.Append(Record{Type: "message", Message: &cp})
}

func (s *Session) PlanPath() string {
	if s == nil || s.Path == "" {
		return ""
	}
	return strings.TrimSuffix(s.Path, ".jsonl") + ".plan.md"
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil
	}
	err := s.f.Close()
	s.f = nil
	return err
}

type Info struct {
	ID      string
	Path    string
	CWD     string
	Model   string
	ModTime time.Time
	Preview string
}

func List(dir, cwd string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := readInfo(path)
		if err != nil {
			continue
		}
		if cwd != "" && info.CWD != "" && filepath.Clean(info.CWD) != filepath.Clean(cwd) {
			continue
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	return out, nil
}

func Latest(dir, cwd string) (Info, error) {
	list, err := List(dir, cwd)
	if err != nil {
		return Info{}, err
	}
	if len(list) == 0 {
		return Info{}, fmt.Errorf("no sessions for this directory")
	}
	return list[0], nil
}

func readInfo(path string) (Info, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Info{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	info := Info{
		ID:      strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		Path:    path,
		ModTime: fi.ModTime(),
	}
	for sc.Scan() {
		var rec Record
		if json.Unmarshal(sc.Bytes(), &rec) != nil {
			continue
		}
		if rec.Type == "meta" {
			info.CWD = rec.CWD
			info.Model = rec.Model
		}
		if rec.Type == "message" && rec.Message != nil && rec.Message.Role == llm.RoleUser && info.Preview == "" {
			info.Preview = rec.Message.Content
			if len(info.Preview) > 80 {
				info.Preview = info.Preview[:80] + "…"
			}
		}
	}
	return info, nil
}

func PathFor(dir, id string) string {
	id = strings.TrimSuffix(id, ".jsonl")
	return filepath.Join(dir, id+".jsonl")
}
