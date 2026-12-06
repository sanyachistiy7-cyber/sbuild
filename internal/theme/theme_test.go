package theme

import "testing"

func TestBuiltinAndNext(t *testing.T) {
	if Builtin("tokyo").Name != "tokyo" {
		t.Fatal("tokyo")
	}
	if Next("night") != "day" {
		t.Fatalf("next %s", Next("night"))
	}
	if Next("rosepine") != "night" {
		t.Fatalf("wrap %s", Next("rosepine"))
	}
}
