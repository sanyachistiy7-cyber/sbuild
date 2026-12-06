package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const (
	Off       = "off"
	Workspace = "workspace"
	ReadOnly  = "read-only"
	Strict    = "strict"
)

type Policy struct {
	Profile string
	CWD     string
	Home    string
}

func New(profile, cwd, home string) *Policy {
	p := strings.ToLower(strings.TrimSpace(profile))
	switch p {
	case Workspace, ReadOnly, Strict, "readonly":
		if p == "readonly" {
			p = ReadOnly
		}
	default:
		p = Off
	}
	absCWD, _ := filepath.Abs(cwd)
	absHome, _ := filepath.Abs(home)
	return &Policy{Profile: p, CWD: absCWD, Home: absHome}
}

func (p *Policy) Active() bool {
	return p != nil && p.Profile != "" && p.Profile != Off
}

func (p *Policy) ShellBlocked() bool {
	if p == nil || !p.Active() {
		return false
	}
	if p.Profile != ReadOnly && p.Profile != Strict {
		return false
	}
	if HasKernelWrap() {
		return false
	}
	return true
}

var (
	bwrapOnce sync.Once
	hasBwrap  bool
)

func HasKernelWrap() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	bwrapOnce.Do(func() {
		_, err := exec.LookPath("bwrap")
		hasBwrap = err == nil
	})
	return hasBwrap
}

// Wrap rewrites a command to run inside bubblewrap on Linux when a profile is on.
func (p *Policy) Wrap(name string, args []string, dir string) (string, []string) {
	if p == nil || !p.Active() || !HasKernelWrap() {
		return name, args
	}
	b := p.bwrapArgs(name, args, dir)
	return "bwrap", b
}

func (p *Policy) bwrapArgs(name string, args []string, dir string) []string {
	cwd := p.CWD
	if dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			cwd = abs
		}
	}
	home := p.Home
	tmp := os.TempDir()
	out := []string{"--die-with-parent", "--proc", "/proc", "--dev", "/dev"}
	switch p.Profile {
	case Strict:
		out = append(out,
			"--unshare-net",
			"--ro-bind", "/usr", "/usr",
			"--ro-bind", "/bin", "/bin",
			"--ro-bind", "/lib", "/lib",
		)
		for _, extra := range []string{"/lib64", "/etc"} {
			if st, err := os.Stat(extra); err == nil && st.IsDir() {
				out = append(out, "--ro-bind", extra, extra)
			}
		}
		out = append(out, "--bind", cwd, cwd)
		if home != "" {
			out = append(out, "--bind", home, home)
		}
		if tmp != "" {
			out = append(out, "--bind", tmp, tmp)
		}
	case ReadOnly:
		out = append(out,
			"--unshare-net",
			"--ro-bind", "/", "/",
			"--ro-bind", cwd, cwd,
		)
		if home != "" {
			out = append(out, "--bind", home, home)
		}
		if tmp != "" {
			out = append(out, "--bind", tmp, tmp)
		}
	default: // workspace
		out = append(out, "--ro-bind", "/", "/")
		if cwd != "" {
			out = append(out, "--bind", cwd, cwd)
		}
		if home != "" {
			out = append(out, "--bind", home, home)
		}
		if tmp != "" {
			out = append(out, "--bind", tmp, tmp)
		}
	}
	if cwd != "" {
		out = append(out, "--chdir", cwd)
	}
	out = append(out, name)
	out = append(out, args...)
	return out
}

func (p *Policy) AllowWrite(path string) error {
	if !p.Active() {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if under(abs, p.CWD) || under(abs, p.Home) || isTemp(abs) {
		if p.Profile == ReadOnly && under(abs, p.CWD) && !under(abs, p.Home) {
			return fmt.Errorf("sandbox read-only: cannot write %s", abs)
		}
		return nil
	}
	return fmt.Errorf("sandbox %s: write outside workspace not allowed: %s", p.Profile, abs)
}

func (p *Policy) AllowRead(path string) error {
	if p == nil || p.Profile != Strict {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if under(abs, p.CWD) || under(abs, p.Home) || isTemp(abs) {
		return nil
	}
	return fmt.Errorf("sandbox strict: read outside workspace not allowed: %s", abs)
}

func (p *Policy) Note() string {
	if !p.Active() {
		return ""
	}
	osNote := "userspace path policy"
	if HasKernelWrap() {
		osNote = "bubblewrap + userspace path policy"
	} else if runtime.GOOS == "windows" {
		osNote = "Windows has no Landlock/Seatbelt; file tools are gated, shell is blocked in read-only/strict"
	} else {
		osNote = "userspace path policy (install bwrap for kernel isolation)"
	}
	return fmt.Sprintf("sandbox=%s (%s)", p.Profile, osNote)
}

func under(path, root string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != "" && !strings.HasPrefix(rel, ".."))
}

func isTemp(path string) bool {
	tmp := os.TempDir()
	if tmp == "" {
		return false
	}
	abs, err := filepath.Abs(tmp)
	if err != nil {
		return false
	}
	return under(path, abs)
}
