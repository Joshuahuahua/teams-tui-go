package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDetectKittyGraphics(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"ghostty term", map[string]string{"TERM": "xterm-ghostty"}, true},
		{"ghostty program", map[string]string{"TERM_PROGRAM": "ghostty"}, true},
		{"kitty window", map[string]string{"KITTY_WINDOW_ID": "1"}, true},
		{"alacritty", map[string]string{"TERM": "alacritty", "TERM_PROGRAM": "alacritty"}, false},
		{"tmux only", map[string]string{"TERM": "tmux-256color", "TERM_PROGRAM": "tmux"}, false},
	}
	for _, c := range cases {
		if got := detectKittyGraphics(env(c.env)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestResolveKittyGraphicsOverrides(t *testing.T) {
	none := func(string) string { return "" }
	ghostty := func(k string) string {
		if k == "TERM" {
			return "xterm-ghostty"
		}
		return ""
	}
	if !resolveKittyGraphics("kitty", none) {
		t.Error("kitty override should force on")
	}
	if resolveKittyGraphics("halfblock", ghostty) {
		t.Error("halfblock override should force off")
	}
	if !resolveKittyGraphics("auto", ghostty) || resolveKittyGraphics("", none) {
		t.Error("auto should follow detection")
	}
}

func TestKittyFitKeepsAspectInsideBox(t *testing.T) {
	gc, gr := kittyFit(1600, 800, 40, 20, 8, 16)
	if gc != 40 || gr != 10 {
		t.Errorf("landscape fit = %dx%d, want 40x10", gc, gr)
	}
	gc, gr = kittyFit(400, 800, 40, 10, 8, 16)
	if gr != 10 || gc != 10 {
		t.Errorf("portrait fit = %dx%d, want 10x10", gc, gr)
	}
}

func TestKittyPlaceholderLines(t *testing.T) {
	id := uint32(0x010203)
	lines := kittyPlaceholderLines(id, 3, 2)
	if len(lines) != 2 {
		t.Fatalf("rows = %d", len(lines))
	}
	if !strings.HasPrefix(lines[0], "\x1b[38;2;1;2;3m") {
		t.Errorf("missing id colour: %q", lines[0])
	}
	if n := strings.Count(lines[1], string(rune(0x10EEEE))); n != 3 {
		t.Errorf("placeholders = %d, want 3", n)
	}
	if !utf8.ValidString(lines[0]) {
		t.Error("invalid utf8")
	}
}

func TestKittyTransmitSeqUsesFileMediumAndVirtualPlacement(t *testing.T) {
	seq := kittyTransmitSeq(7, "/tmp/x.png", 10, 5)
	for _, want := range []string{"a=T", "U=1", "t=f", "f=100", "i=7", "c=10", "r=5", "q=2"} {
		if !strings.Contains(seq, want) {
			t.Errorf("missing %s in %q", want, seq)
		}
	}
}
