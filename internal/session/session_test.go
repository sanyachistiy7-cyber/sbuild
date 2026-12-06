package session

import (
	"path/filepath"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/llm"
)

func TestCreateAppendOpen(t *testing.T) {
	dir := t.TempDir()
	s, err := Create(dir, dir, "grok-4.5")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(llm.Message{Role: llm.RoleUser, Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	s2, msgs, err := Open(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if s2.Model != "grok-4.5" {
		t.Fatalf("model %s", s2.Model)
	}
	if len(msgs) != 1 || msgs[0].Content != "hello" {
		t.Fatalf("%+v", msgs)
	}
	list, err := List(dir, dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v %v", list, err)
	}
	if filepath.Base(list[0].Path) != filepath.Base(s.Path) {
		t.Fatalf("path %s", list[0].Path)
	}
}
