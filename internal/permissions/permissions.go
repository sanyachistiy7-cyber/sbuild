package permissions

import (
	"context"
	"fmt"
	"sync"
)

type Decision int

const (
	Deny Decision = iota
	AllowOnce
	AllowAlways
	Yolo
)

func (d Decision) Allowed() bool {
	return d == AllowOnce || d == AllowAlways || d == Yolo
}

type Request struct {
	Tool   string
	Detail string
}

type Prompter interface {
	Ask(ctx context.Context, req Request) (Decision, error)
}

type Gate struct {
	mu          sync.Mutex
	Yolo        bool
	grants      map[string]bool
	AskFn       Prompter
	persistPath string
}

func New(yolo bool, ask Prompter) *Gate {
	return &Gate{Yolo: yolo, grants: map[string]bool{}, AskFn: ask}
}

func (g *Gate) SetYolo(v bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.Yolo = v
}

func (g *Gate) IsYolo() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.Yolo
}

func (g *Gate) Check(ctx context.Context, tool, detail string, readOnly bool) (Decision, error) {
	if readOnly {
		return AllowOnce, nil
	}
	g.mu.Lock()
	if g.Yolo {
		g.mu.Unlock()
		return Yolo, nil
	}
	key := tool + "\x00" + detail
	if g.grants[key] || g.grants[tool] {
		g.mu.Unlock()
		return AllowAlways, nil
	}
	ask := g.AskFn
	g.mu.Unlock()
	if ask == nil {
		return Deny, fmt.Errorf("blocked %s (no approval in this mode; pass --yolo)", tool)
	}
	d, err := ask.Ask(ctx, Request{Tool: tool, Detail: detail})
	if err != nil {
		return Deny, err
	}
	if d == Yolo {
		g.SetYolo(true)
	}
	if d == AllowAlways {
		g.mu.Lock()
		g.grants[key] = true
		g.mu.Unlock()
		g.save()
	}
	return d, nil
}

// AutoDeny is used for headless runs without --yolo so the process never hangs.
type AutoDeny struct{}

func (AutoDeny) Ask(ctx context.Context, req Request) (Decision, error) {
	return Deny, fmt.Errorf("blocked %s in headless mode without --yolo: %s", req.Tool, req.Detail)
}

type AutoAllow struct{}

func (AutoAllow) Ask(ctx context.Context, req Request) (Decision, error) {
	return Yolo, nil
}
