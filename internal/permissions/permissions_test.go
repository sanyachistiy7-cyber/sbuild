package permissions

import (
	"context"
	"testing"
)

func TestReadOnlyAutoAllow(t *testing.T) {
	g := New(false, AutoDeny{})
	d, err := g.Check(context.Background(), "read_file", "x", true)
	if err != nil || !d.Allowed() {
		t.Fatalf("%v %v", d, err)
	}
}

func TestHeadlessDenyMutating(t *testing.T) {
	g := New(false, AutoDeny{})
	d, err := g.Check(context.Background(), "write_file", "a.txt", false)
	if d.Allowed() || err == nil {
		t.Fatalf("expected deny, got %v %v", d, err)
	}
}

func TestYoloAllows(t *testing.T) {
	g := New(true, AutoDeny{})
	d, err := g.Check(context.Background(), "run_terminal_command", "echo hi", false)
	if err != nil || d != Yolo {
		t.Fatalf("%v %v", d, err)
	}
}

type oncePrompter struct{ d Decision }

func (p oncePrompter) Ask(ctx context.Context, req Request) (Decision, error) {
	return p.d, nil
}

func TestAllowAlwaysGrant(t *testing.T) {
	g := New(false, oncePrompter{d: AllowAlways})
	d, err := g.Check(context.Background(), "write_file", "a.txt", false)
	if err != nil || d != AllowAlways {
		t.Fatalf("%v %v", d, err)
	}
	g.AskFn = AutoDeny{}
	d, err = g.Check(context.Background(), "write_file", "a.txt", false)
	if err != nil || d != AllowAlways {
		t.Fatalf("grant not remembered: %v %v", d, err)
	}
}

func TestPersistGrants(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/grants.json"
	g := New(false, oncePrompter{d: AllowAlways})
	g.Persist(path)
	if _, err := g.Check(context.Background(), "write_file", "a.txt", false); err != nil {
		t.Fatal(err)
	}
	g2 := New(false, AutoDeny{})
	g2.Persist(path)
	d, err := g2.Check(context.Background(), "write_file", "a.txt", false)
	if err != nil || d != AllowAlways {
		t.Fatalf("loaded grant: %v %v", d, err)
	}
}
