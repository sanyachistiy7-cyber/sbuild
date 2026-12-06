package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAndDiscoverPriority(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, ".sbuild", "skills", "commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "skills", "commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	local := []byte("---\nname: commit\ndescription: Local commit skill\n---\n# local\n")
	user := []byte("---\nname: commit\ndescription: User commit skill\n---\n# user\n")
	if err := os.WriteFile(filepath.Join(cwd, ".sbuild", "skills", "commit", "SKILL.md"), local, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "skills", "commit", "SKILL.md"), user, 0o644); err != nil {
		t.Fatal(err)
	}
	got := Discover(cwd, home)
	if len(got) != 1 || got[0].Description != "Local commit skill" {
		t.Fatalf("%+v", got)
	}
}

func TestClaudeCompatOptIn(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, ".claude", "skills", "ship"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".claude", "skills", "ship", "SKILL.md"), []byte("---\nname: ship\ndescription: Ship it\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cwd, ".claude", "skills", "shell"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".claude", "skills", "shell", "SKILL.md"), []byte("---\nname: shell\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	off := Discover(cwd, home)
	for _, s := range off {
		if s.Name == "ship" {
			t.Fatal("claude skills must be opt-in")
		}
	}
	on := Discover(cwd, home, Options{Claude: true})
	found := false
	for _, s := range on {
		if s.Name == "shell" {
			t.Fatal("vendor default shell skill should be skipped")
		}
		if s.Name == "ship" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected ship skill")
	}
}

func TestMatchKeywords(t *testing.T) {
	sk := []Skill{{Name: "review", Description: "Review a pull request before merge"}}
	got := Match(sk, "please review this PR")
	if len(got) != 1 {
		t.Fatalf("match: %+v", got)
	}
}
