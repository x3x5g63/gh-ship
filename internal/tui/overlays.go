package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/x3x5g63/gh-ship/internal/github"
)

var wholeRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// FilterRepositories narrows repositories by space-separated words and optionally prepends a typed owner/name.
func FilterRepositories(repos []github.Repository, query string) []github.Repository {
	typed := strings.TrimSpace(query)
	words := strings.Fields(strings.ToLower(typed))

	var shown []github.Repository
	hasExact := false
	for _, r := range repos {
		lower := strings.ToLower(r.Name)
		if lower == strings.ToLower(typed) {
			hasExact = true
		}
		match := true
		for _, w := range words {
			if !strings.Contains(lower, w) {
				match = false
				break
			}
		}
		if match {
			shown = append(shown, r)
		}
	}
	if wholeRepoRe.MatchString(typed) && !hasExact {
		shown = append([]github.Repository{{Name: typed, Typed: true}}, shown...)
	}
	return shown
}

// RepoMenuHit records a clickable row in the repository picker modal.
type RepoMenuHit struct {
	Y    int
	Name string
}

// OverlayPanel composites a modal panel centered over a (optionally dimmed) background TUI view via lipgloss/v2 Compositor.
func OverlayPanel(bg, panel string, termW, termH int, dimBg bool) (string, Rect) {
	if termW <= 0 || termH <= 0 {
		return bg, Rect{}
	}
	clipped := lipgloss.NewStyle().MaxWidth(termW).MaxHeight(termH).Render(panel)
	panelW, panelH := lipgloss.Size(clipped)
	leftX := max(0, (termW-panelW)/2)
	topY := max(0, (termH-panelH)/2)

	bgLines := strings.Split(bg, "\n")
	baseLines := make([]string, termH)
	for y := range termH {
		line := ""
		if y < len(bgLines) {
			line = bgLines[y]
		}
		if dimBg {
			baseLines[y] = StyleDim.Render(PadRight(ansi.Strip(line), termW))
		} else {
			baseLines[y] = PadRight(line, termW)
		}
	}
	base := strings.Join(baseLines, "\n")
	out := lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(clipped).X(leftX).Y(topY).Z(1),
	).Render()
	return out, Rect{X: leftX, Y: topY, W: panelW, H: panelH}
}

// OverlayBottom composites a floating box (such as a toast) near the bottom center via lipgloss/v2 Compositor.
func OverlayBottom(bg, box string, termW, bottomMargin int) string {
	bgLines := strings.Split(bg, "\n")
	bgH := len(bgLines)
	if termW <= 0 || bgH <= 0 {
		return bg
	}
	clipped := lipgloss.NewStyle().MaxWidth(termW).MaxHeight(bgH).Render(box)
	boxW, boxH := lipgloss.Size(clipped)
	leftX := max(0, (termW-boxW)/2)
	startY := max(0, bgH-boxH-bottomMargin)
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(bg),
		lipgloss.NewLayer(clipped).X(leftX).Y(startY).Z(1),
	).Render()
}

// RenderRepoMenu renders the centered [G] repository switcher overlay over bg.
func RenderRepoMenu(
	bg string,
	repos []github.Repository,
	shown []github.Repository,
	current string,
	query string,
	selectedIdx int,
	scrollY int,
	loading bool,
	errMsg string,
	required bool,
	termW, termH int,
	now time.Time,
) (string, []RepoMenuHit, Rect) {
	modalW := clampInt(termW-6, 44, 100)
	modalH := clampInt(termH-6, 14, 34)
	innerW := modalW - 2
	innerH := modalH - 2

	typed := strings.TrimSpace(query)
	var note string
	switch {
	case loading:
		note = "asking github…"
	case typed != "":
		count := 0
		for _, r := range shown {
			if !r.Typed {
				count++
			}
		}
		note = fmt.Sprintf("%d of %d", count, len(repos))
	case len(repos) > 0:
		note = fmt.Sprintf("%d you can see", len(repos))
	}
	corner := "esc closes"
	if required {
		corner = "pick one to watch"
	}

	var lines []string
	// Prompt line.
	var promptText string
	if query == "" {
		promptText = StyleDim.Render("type to narrow it down, or a whole owner/name")
	} else {
		promptText = query + StyleAccentBd.Render("█")
	}
	lines = append(lines, " "+StyleAccentBd.Render(">")+" "+TruncateText(promptText, innerW-4))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	if errMsg != "" {
		lines = append(lines, " "+StyleBad.Render(TruncateText(errMsg, innerW-2)))
	}

	listCap := max(1, innerH-len(lines))
	if selectedIdx >= 0 && selectedIdx < len(shown) {
		if selectedIdx < scrollY {
			scrollY = selectedIdx
		} else if selectedIdx >= scrollY+listCap {
			scrollY = selectedIdx - listCap + 1
		}
	}
	scrollY = clampInt(scrollY, 0, max(0, len(shown)-listCap))

	nameCells := clampInt(int(float64(innerW)*0.40), 22, 38)
	topY := (termH - modalH) / 2
	var hits []RepoMenuHit

	for row := range listCap {
		idx := scrollY + row
		if idx >= len(shown) {
			break
		}
		r := shown[idx]
		picked := idx == selectedIdx
		watching := r.Name == current

		marker := " "
		if picked {
			marker = StyleAccentBd.Render("▎")
		}
		prefix := ""
		if r.Typed {
			prefix = StyleAccent.Render("open ")
		}

		owner, name, hasSlash := strings.Cut(r.Name, "/")
		var nameStyled string
		if hasSlash {
			nStyle := StyleText
			if r.Archived {
				nStyle = StyleDim
			}
			if picked || watching {
				nStyle = nStyle.Bold(true)
			}
			nameStyled = prefix + StyleDim.Render(owner+"/") + nStyle.Render(name)
		} else {
			nameStyled = prefix + StyleBold.Render(r.Name)
		}
		nameCol := PadRight(TruncateText(nameStyled, nameCells), nameCells)

		rightTag := ""
		rightStyle := StyleDim
		switch {
		case r.Typed:
			rightTag = "github.com"
			rightStyle = StyleAccent
		case watching:
			rightTag = "watching"
			rightStyle = StyleAccent
		case r.Archived:
			rightTag = "archived"
		default:
			rightTag = FormatRepoAgo(r.PushedAt, now)
		}
		rightW := max(10, lipgloss.Width(rightTag))
		descW := max(0, innerW-nameCells-rightW-5)
		descCol := PadRight(StyleDim.Render(TruncateText(r.Description, descW)), descW)

		rowLine := marker + nameCol + "  " + descCol + " " + rightStyle.Render(rightTag)
		if picked {
			rowLine = PadRight(rowLine, innerW)
		}
		lines = append(lines, rowLine)
		hits = append(hits, RepoMenuHit{
			Y:    topY + 1 + len(lines) - 1,
			Name: r.Name,
		})
	}

	if len(shown) == 0 && !loading && errMsg == "" {
		msg := "no repositories match"
		if len(repos) == 0 {
			msg = "no repositories found"
		}
		lines = append(lines, "")
		lines = append(lines, "   "+StyleDim.Render(msg))
	}

	panel := RenderPanel("repositories", note, corner, ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	view, modalRect := OverlayPanel(bg, panel, termW, termH, true)
	return view, hits, modalRect
}

// RenderHelpModal renders the centered [?] keyboard shortcuts overlay over bg.
func RenderHelpModal(bg string, termW, termH int) string {
	type shortcut struct {
		key, desc string
	}
	items := []shortcut{
		{"j / ↓", "next pr/run, commit, file"},
		{"k / ↑", "prev pr/run, commit, file"},
		{"l / → / tab", "prs: next pane · runs: job"},
		{"h / ← / shift+tab", "prs: prev pane · runs: job"},
		{"[ / ]", "prs: switch pr tabs"},
		{"d", "prs: jump to files changed"},
		{"t", "prs: checks / post-merge"},
		{"i / V", "prs: comment / diff range"},
		{"x", "prs: resolve thread"},
		{"D", "prs: toggle draft / ready"},
		{"A", "prs: review / approve pr"},
		{"U", "prs: update from base"},
		{"M", "prs: merge pr"},
		{"X", "prs: resolve conflicts"},
		{"R", "runs: rerun failed / all jobs"},
		{"v", "switch prs ↔ runs view"},
		{"n / p", "prs: file · runs: step"},
		{"e / E", "runs: next/prev failure"},
		{"c", "copy link (pr or job/run)"},
		{"y", "runs: copy failure report"},
		{"C", "runs: copy full log"},
		{"o / enter", "open or inspect commit"},
		{"b / B", "runs: prev main, and back"},
		{"z", "tall view (prs) / log"},
		{"w", "runs: wrap long log lines"},
		{"m", "prs: open · runs: main"},
		{"f", "prs: @me · runs: branch"},
		{"a", "prs: active · runs: run"},
		{"s", "prs: viewed · runs: skipped"},
		{"pgup / pgdn", "scroll pane"},
		{"home / end", "top/end of pane"},
		{"space / r", "refresh now"},
		{"g", "watch another repository"},
		{"1 - 4", "narrow: switch tab/pane"},
		{"esc", "close overlay / tall mode"},
		{"?", "show or hide this help"},
		{"q", "quit"},
	}

	modalW := min(termW-4, 96)
	twoCol := modalW >= 78
	rows := len(items)
	if twoCol {
		rows = (len(items) + 1) / 2
	}
	modalH := min(termH-4, rows+4)
	innerW := modalW - 2

	formatEntry := func(s shortcut, colW int) string {
		k := PadRight(StyleAccentBd.Render(s.key), 18)
		d := StyleText.Render(TruncateText(s.desc, max(8, colW-19)))
		return PadRight(k+" "+d, colW)
	}

	var lines []string
	if twoCol {
		colW := (innerW - 4) / 2
		for r := range rows {
			left := formatEntry(items[r], colW)
			right := ""
			if r+rows < len(items) {
				right = formatEntry(items[r+rows], colW)
			}
			lines = append(lines, " "+left+"  "+right)
		}
	} else {
		for r := 0; r < min(len(items), modalH-3); r++ {
			lines = append(lines, " "+formatEntry(items[r], innerW-2))
		}
	}

	panel := RenderPanel("keys", "", "esc closes", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	view, _ := OverlayPanel(bg, panel, termW, termH, true)
	return view
}
