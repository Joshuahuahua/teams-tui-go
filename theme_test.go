package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadThemeDefaultAndOverride(t *testing.T) {
	th, err := LoadTheme("")
	if err != nil || th.Colors["cyan"] != "#00D7D7" {
		t.Fatalf("default theme wrong: %v %v", th.Colors["cyan"], err)
	}

	p := filepath.Join(t.TempDir(), "t.json")
	os.WriteFile(p, []byte(`{"name":"x","colors":{"cyan":"#112233","bogus":"#000000","red":"nope"}}`), 0o600)
	th, err = LoadTheme(p)
	if err == nil {
		t.Fatal("expected error for unknown role and invalid value")
	}
	if th.Colors["cyan"] != "#112233" {
		t.Errorf("valid override not applied: %s", th.Colors["cyan"])
	}
	if th.Colors["red"] != "#FF4444" {
		t.Errorf("invalid value should keep default, got %s", th.Colors["red"])
	}
	ApplyTheme(th)
	if string(colCyan) != "#112233" {
		t.Errorf("ApplyTheme did not set colCyan")
	}
	ApplyTheme(BuiltinTheme())
}
