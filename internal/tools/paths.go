package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func resolvePath(cwd, p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("empty path")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	cleaned, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return cleaned, nil
}

func relDisplay(cwd, abs string) string {
	rel, err := filepath.Rel(cwd, abs)
	if err != nil {
		return abs
	}
	return rel
}

func isProbablyBinary(b []byte) bool {
	n := len(b)
	if n > 8000 {
		n = 8000
	}
	if n == 0 {
		return false
	}
	zeros := 0
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			zeros++
		}
	}
	return zeros > 0
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
