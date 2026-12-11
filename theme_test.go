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

func TestNextTheme(t *testing.T) {
	names := []string{"a", "b", "c"}
	if got := nextTheme(names, "b"); got != "c" {
		t.Fatalf("got %q", got)
	}
	if got := nextTheme(names, "c"); got != "a" {
		t.Fatalf("got %q", got)
	}
	if got := nextTheme(names, "/some/path.json"); got != "a" {
		t.Fatalf("got %q", got)
	}
}

func TestHighlightFor(t *testing.T) {
	if got := highlightFor("#000000"); got != "#1a1a1a" {
		t.Fatalf("dark: %q", got)
	}
	if got := highlightFor("#ffffff"); got != "#e5e5e5" {
		t.Fatalf("light: %q", got)
	}
}

func TestParseOSC11(t *testing.T) {
	if got := parseOSC11([]byte("\x1b]11;rgb:0909/0303/0000\x1b\\")); got != "#090300" {
		t.Fatalf("got %q", got)
	}
	if got := parseOSC11([]byte("nope")); got != "" {
		t.Fatalf("got %q", got)
	}
}
