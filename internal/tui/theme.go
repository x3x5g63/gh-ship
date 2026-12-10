package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// ANSI 16 color palette — adapts natively to whatever terminal theme the user runs.
var (
	ColorAccent = lipgloss.Color("3") // Yellow / Amber
	ColorOK     = lipgloss.Color("2") // Green
	ColorBad    = lipgloss.Color("1") // Red
	ColorWarn   = lipgloss.Color("3") // Yellow
	ColorInfo   = lipgloss.Color("6") // Cyan
	ColorDim    = lipgloss.Color("8") // Bright Black / Gray
	ColorText   = lipgloss.NoColor{}  // Terminal default foreground
)

var (
	StyleAccent   = lipgloss.NewStyle().Foreground(ColorAccent)
	StyleAccentBd = lipgloss.NewStyle().Foreground(ColorAccent).Bold(true)
	StyleOK       = lipgloss.NewStyle().Foreground(ColorOK)
	StyleBad      = lipgloss.NewStyle().Foreground(ColorBad)
	StyleBadBd    = lipgloss.NewStyle().Foreground(ColorBad).Bold(true)
	StyleWarn     = lipgloss.NewStyle().Foreground(ColorWarn)
	StyleInfo     = lipgloss.NewStyle().Foreground(ColorInfo)
	StyleDim      = lipgloss.NewStyle().Foreground(ColorDim)
	StyleText     = lipgloss.NewStyle()
	StyleBold     = lipgloss.NewStyle().Bold(true)
	StyleSelected = lipgloss.NewStyle().Bold(true).Reverse(true)
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// StateColor returns the semantic ANSI color for a GitHub state.
func StateColor(state string) lipgloss.TerminalColor {
	switch state {
	case "success":
		return ColorOK
	case "failure":
		return ColorBad
	case "running", "queued":
		return ColorAccent
	default:
		return ColorDim
	}
}

// StatusIcon renders a styled single-cell status icon for a build, job, or step.
func StatusIcon(state string, frame int) string {
	switch state {
	case "running":
		glyph := spinnerFrames[frame%len(spinnerFrames)]
		return StyleAccent.Render(glyph)
	case "queued":
		return StyleDim.Render("○")
	case "pending":
		return StyleDim.Render("◌")
	case "success":
		return StyleOK.Render("✓")
	case "failure":
		return StyleBad.Render("✗")
	case "cancelled":
		return StyleDim.Render("–")
	case "skipped":
		return StyleDim.Render("⊘")
	default:
		return StyleDim.Render("·")
	}
}

// FormatDuration formats seconds as "7m 12s", "45s", or "1h 5m".
func FormatDuration(seconds float64) string {
	s := max(0, int(math.Round(seconds)))
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	if s < 3600 {
		if s%60 == 0 {
			return fmt.Sprintf("%dm", s/60)
		}
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, (s%3600)/60)
}

// FormatTick formats a timeline axis tick mark ("0", "30s", "2m", "2m30s").
func FormatTick(seconds int) string {
	if seconds == 0 {
		return "0"
	}
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	if seconds%60 == 0 {
		return fmt.Sprintf("%dm", seconds/60)
	}
	return fmt.Sprintf("%dm%ds", seconds/60, seconds%60)
}

// TickStep picks a clean axis step so at most `most` ticks appear across `span`.
func TickStep(span float64, most int) int {
	if most < 1 {
		most = 1
	}
	for _, step := range []int{5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200} {
		if span/float64(step) <= float64(most) {
			return step
		}
	}
	return 14400
}

// FormatAgo formats an ISO timestamp relative to now ("now", "3m ago", "2h ago", "4d ago").
func FormatAgo(iso string, now time.Time) string {
	t, ok := github.ParseTime(iso)
	if !ok {
		return ""
	}
	s := max(0, int(now.Sub(t).Seconds()))
	if s < 60 {
		return "now"
	}
	if s < 3600 {
		return fmt.Sprintf("%dm ago", s/60)
	}
	if s < 86400 {
		return fmt.Sprintf("%dh ago", s/3600)
	}
	return fmt.Sprintf("%dd ago", s/86400)
}

// FormatRepoAgo formats a repository's pushedAt relative to now.
func FormatRepoAgo(iso string, now time.Time) string {
	t, ok := github.ParseTime(iso)
	if !ok {
		return ""
	}
	s := max(0, int(now.Sub(t).Seconds()))
	if s < 60 {
		return "just now"
	}
	if s < 3600 {
		return fmt.Sprintf("%dm ago", s/60)
	}
	if s < 86400 {
		return fmt.Sprintf("%dh ago", s/3600)
	}
	if s < 86400*60 {
		return fmt.Sprintf("%dd ago", s/86400)
	}
	return fmt.Sprintf("%d months ago", s/86400/30)
}

// TruncateText truncates plain text to maxCells visual width, adding "…" if needed.
func TruncateText(s string, maxCells int) string {
	if maxCells <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxCells {
		return s
	}
	if maxCells == 1 {
		return "…"
	}
	var sb strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw >= maxCells {
			break
		}
		sb.WriteRune(r)
		w += rw
	}
	sb.WriteRune('…')
	return sb.String()
}

// PadRight pads a potentially ANSI-styled string with spaces to target visual width.
func PadRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}
