package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWorkspaceWrite(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	p := New(Workspace, cwd, home)
	inside := filepath.Join(cwd, "a.txt")
	if err := p.AllowWrite(inside); err != nil {
		t.Fatal(err)
	}
	if err := p.AllowWrite(filepath.Join(home, "x")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(os.TempDir(), "sbuild-sandbox-outside-"+t.Name())
	// temp is allowed
	if err := p.AllowWrite(filepath.Join(os.TempDir(), "sbuild-test-write")); err != nil {
		t.Fatal(err)
	}
	_ = outside
}

func TestReadOnlyBlocksProjectWrite(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	p := New(ReadOnly, cwd, home)
	if err := p.AllowWrite(filepath.Join(cwd, "a.txt")); err == nil {
		t.Fatal("expected deny")
	}
	if err := p.AllowWrite(filepath.Join(home, "ok")); err != nil {
		t.Fatal(err)
	}
	if HasKernelWrap() {
		if p.ShellBlocked() {
			t.Fatal("bwrap present: shell should be wrapped, not blocked")
		}
	} else if !p.ShellBlocked() {
		t.Fatal("shell should be blocked without kernel wrap")
	}
}

func TestBwrapArgsWorkspace(t *testing.T) {
	p := New(Workspace, "/proj", "/home/u/.sbuild")
	args := p.bwrapArgs("bash", []string{"-lc", "echo hi"}, "/proj")
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--ro-bind") || !strings.Contains(joined, "--bind") || !strings.Contains(joined, "bash") {
		t.Fatalf("%v", args)
	}
	if strings.Contains(joined, "--unshare-net") {
		t.Fatal("workspace should allow network")
	}
}

func TestStrictRead(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	p := New(Strict, cwd, home)
	if err := p.AllowRead(filepath.Join(cwd, "a.txt")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join("C:\\", "Windows", "System32", "drivers", "etc", "hosts")
	if runtime.GOOS != "windows" {
		other = "/etc/passwd"
	}
	if err := p.AllowRead(other); err == nil {
		t.Fatal("expected deny read")
	}
}
