package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestRenderMarkdownConstructsAndWidthBounds(t *testing.T) {
	md := strings.Join([]string{
		"# Highlights",
		"",
		"Supports [Apple Pay](https://example.com) and resolves #14 for @mira.",
		"",
		"- **Fast**: uses `ApplePaySession.canMakePayments()`",
		"- [x] Added unit tests",
		"- [ ] Verify Safari",
		"1. First step",
		"",
		"> Fallback card button must stay visible.",
		"",
		"| Metric | Before | This PR |",
		"| --- | --- | --- |",
		"| Checkout steps | 4 | 2 |",
		"| Bundle delta | 0 KB | +1.4 KB |",
		"",
		"```js",
		"console.log('ready')",
		"```",
		"",
		"<details>",
		"<summary>Testing notes</summary>",
		"Verified on iOS Simulator.",
		"</details>",
		"---",
	}, "\n")

	const width = 46
	lines := RenderMarkdown(md, width)
	if len(lines) == 0 {
		t.Fatal("expected rendered markdown lines")
	}

	joined := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{
		"Highlights",
		"Apple Pay",
		"#14",
		"@mira",
		"• Fast:",
		"☑ Added unit tests",
		"☐ Verify Safari",
		"1. First step",
		"▎ Fallback card button",
		"Metric",
		"Checkout steps",
		"┌─ js",
		"console.log('ready')",
		"▸ Testing notes",
		"Verified on iOS Simulator.",
		"────",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rendered markdown missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "https://example.com") || strings.Contains(joined, "<details>") {
		t.Fatalf("expected markdown link URL and raw details tag stripped:\n%s", joined)
	}

	for idx, line := range lines {
		if w := lipgloss.Width(line); w > width {
			t.Fatalf("line %d exceeded width %d (got %d): %q", idx, width, w, line)
		}
	}
}
