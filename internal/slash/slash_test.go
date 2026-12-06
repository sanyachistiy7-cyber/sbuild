package slash

import (
	"strings"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
	"github.com/sanyachistiy7-cyber/sbuild/internal/skills"
)

func TestParseHelpAndSkill(t *testing.T) {
	cfg := config.Defaults()
	if r := Parse("hello", cfg, nil); r.Handled {
		t.Fatal("plain text should not be a command")
	}
	r := Parse("/help", cfg, nil)
	if !r.Handled || r.Kind != Help || !strings.Contains(r.Info, "/model") {
		t.Fatalf("%+v", r)
	}
	sk := []skills.Skill{{Name: "commit", Description: "make a commit", Body: "do it", Invocable: true}}
	r = Parse("/commit fix typo", cfg, sk)
	if r.Kind != Skill || r.Skill.Name != "commit" || r.Arg != "fix typo" {
		t.Fatalf("%+v", r)
	}
	r = Parse("/dashboard", cfg, nil)
	if r.Kind != Dashboard || !r.Handled {
		t.Fatalf("dashboard %+v", r)
	}
}
