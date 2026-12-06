package plugins

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestInstallLocalAndRemove(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "plugin.toml"), []byte("name = \"demo\"\ndescription = \"d\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "skills", "hello"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "skills", "hello", "SKILL.md"), []byte("---\nname: hello\n---\n# hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.Home = t.TempDir()
	cfg.CWD = t.TempDir()
	if _, err := Install(cfg, src, false); err == nil {
		t.Fatal("expected trust error")
	}
	inst, err := Install(cfg, src, true)
	if err != nil {
		t.Fatal(err)
	}
	if inst.Name != "demo" {
		t.Fatalf("name %s", inst.Name)
	}
	dirs := SkillDirs(cfg)
	if len(dirs) != 1 {
		t.Fatalf("skill dirs %v", dirs)
	}
	if _, err := os.Stat(filepath.Join(dirs[0], "hello", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if err := Remove(cfg, "demo"); err != nil {
		t.Fatal(err)
	}
	if len(SkillDirs(cfg)) != 0 {
		t.Fatal("expected empty after remove")
	}
}
