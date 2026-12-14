package syntax

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestHighlighterLinesAndCache(t *testing.T) {
	h := New("")
	code := "package main\nfunc hello() string { return \"hi\" }\n"
	lines := h.Lines("main.go", code)
	if len(lines) < 2 {
		t.Fatalf("expected >=2 tokenized lines, got %d", len(lines))
	}
	rendered := RenderLine(lines[1], lipgloss.NewStyle())
	if !strings.Contains(rendered, "hello") {
		t.Fatalf("expected rendered line to contain 'hello', got %q", rendered)
	}
	// Second call hits cache.
	cached := h.Lines("main.go", code)
	if len(cached) != len(lines) {
		t.Fatalf("expected cached length %d, got %d", len(lines), len(cached))
	}
}
