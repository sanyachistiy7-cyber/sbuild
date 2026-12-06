//go:build windows

package webui

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func openWindow(url, home string) (*exec.Cmd, error) {
	hideConsoleIfAlone()
	profile := filepath.Join(home, "app-profile")
	_ = os.MkdirAll(profile, 0o755)
	exes := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	args := []string{"--app=" + url, "--user-data-dir=" + profile, "--no-first-run"}
	for _, exe := range exes {
		if exe == "" {
			continue
		}
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		cmd := exec.Command(exe, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			continue
		}
		return cmd, nil
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

func hideConsoleIfAlone() {
	k := windows.NewLazySystemDLL("kernel32.dll")
	u := windows.NewLazySystemDLL("user32.dll")
	getList := k.NewProc("GetConsoleProcessList")
	getWnd := k.NewProc("GetConsoleWindow")
	show := u.NewProc("ShowWindow")
	var buf [8]uint32
	n, _, _ := getList.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n != 1 {
		return
	}
	hwnd, _, _ := getWnd.Call()
	if hwnd != 0 {
		show.Call(hwnd, 0) // SW_HIDE
	}
}
