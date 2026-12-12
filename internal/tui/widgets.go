package tui

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// RenderPanel draws a single-line framed box with title, note, and corner embedded in the top border.
func RenderPanel(title, note, corner string, cornerColor lipgloss.TerminalColor, width, height int, focused bool, borderColor lipgloss.TerminalColor, body string) string {
	if width < 4 || height < 3 {
		return ""
	}
	if borderColor == nil {
		if focused {
			borderColor = ColorAccent
		} else {
			borderColor = ColorDim
		}
	}
	bStyle := lipgloss.NewStyle().Foreground(borderColor)
	tStyle := StyleBold
	if focused {
		tStyle = StyleAccentBd
	} else if borderColor == ColorBad {
		tStyle = StyleBadBd
	}

	// Build top border: ┌─ title ─ note ────── corner ─┐
	var leftParts []string
	if title != "" {
		leftParts = append(leftParts, tStyle.Render(title))
	}
	if note != "" {
		leftParts = append(leftParts, StyleDim.Render(note))
	}
	leftLabel := strings.Join(leftParts, bStyle.Render(" ─ "))
	if leftLabel != "" {
		leftLabel = bStyle.Render("─ ") + leftLabel + bStyle.Render(" ")
	}

	rightLabel := ""
	if corner != "" {
		cStyle := StyleDim
		if cornerColor != nil {
			cStyle = lipgloss.NewStyle().Foreground(cornerColor)
		}
		rightLabel = bStyle.Render(" ") + cStyle.Render(corner) + bStyle.Render("─")
	}

	return renderBoxedPanel(leftLabel, rightLabel, width, height, focused, borderColor, body)
}

func renderBoxedPanel(leftLabel, rightLabel string, width, height int, focused bool, borderColor lipgloss.TerminalColor, body string) string {
	if width < 4 || height < 3 {
		return ""
	}
	if borderColor == nil {
		if focused {
			borderColor = ColorAccent
		} else {
			borderColor = ColorDim
		}
	}
	bStyle := lipgloss.NewStyle().Foreground(borderColor)
	innerW := width - 2
	innerH := height - 2

	// Trim leftLabel if top border overflows innerW.
	leftW := lipgloss.Width(leftLabel)
	rightW := lipgloss.Width(rightLabel)
	if leftW+rightW > innerW {
		availLeft := max(0, innerW-rightW)
		if availLeft < 4 {
			leftLabel = ""
			rightLabel = ansi.Truncate(rightLabel, innerW, "")
		} else {
			leftLabel = ansi.Truncate(leftLabel, availLeft-1, "…") + bStyle.Render(" ")
		}
		leftW = lipgloss.Width(leftLabel)
		rightW = lipgloss.Width(rightLabel)
	}
	fillW := max(0, innerW-leftW-rightW)
	topLine := bStyle.Render("┌") + leftLabel + bStyle.Render(strings.Repeat("─", fillW)) + rightLabel + bStyle.Render("┐")
	botLine := bStyle.Render("└" + strings.Repeat("─", innerW) + "┘")

	bodyLines := strings.Split(body, "\n")
	var out strings.Builder
	out.WriteString(topLine)
	out.WriteByte('\n')
	vert := bStyle.Render("│")
	for row := range innerH {
		line := ""
		if row < len(bodyLines) {
			line = bodyLines[row]
		}
		line = ansi.Truncate(line, innerW, "")
		line = PadRight(line, innerW)
		out.WriteString(vert)
		out.WriteString(line)
		out.WriteString(vert)
		out.WriteByte('\n')
	}
	out.WriteString(botLine)
	return out.String()
}

// RenderKeycap renders an actionable key label like "[c] copy link".
func RenderKeycap(key, label string, strong bool) string {
	k := StyleDim.Render("[") + StyleAccentBd.Render(key) + StyleDim.Render("]")
	if label == "" {
		return k
	}
	if strong {
		return k + " " + StyleBold.Render(label)
	}
	return k + " " + StyleText.Render(label)
}

// RenderToggle renders a filter/state toggle like "[m] ■ main" or "[m] □ main".
func RenderToggle(key, label string, checked, active bool) string {
	k := StyleDim.Render("[") + StyleAccentBd.Render(key) + StyleDim.Render("]")
	box := StyleDim.Render("□")
	lblStyle := StyleDim
	if checked {
		box = StyleAccentBd.Render("■")
		lblStyle = StyleBold
	} else if active {
		lblStyle = StyleText
	}
	return k + " " + box + " " + lblStyle.Render(label)
}

// RenderEtaBar renders the block progress bar with uncertainty band and usual tick marker.
func RenderEtaBar(cells int, active bool, elapsed, typical, low, high float64, fillColor lipgloss.TerminalColor, animTick int) string {
	if cells < 4 {
		cells = 4
	}
	known := typical > 0
	span := max(elapsed, max(high, max(typical, 1.0)))

	cellPos := func(sec float64) float64 {
		return clampFloat(sec/span*float64(cells), 0, float64(cells))
	}

	banded := known && high > low
	bandFrom := int(math.Floor(cellPos(low)))
	bandTo := max(bandFrom+1, int(math.Ceil(cellPos(high))))
	typicalCell := min(cells-1, int(math.Floor(cellPos(typical))))
	filledEighths := int(math.Floor(cellPos(elapsed) * 8.0))

	travellerStart := -1
	if active && !known {
		travSpan := max(1, cells-6)
		travellerStart = animTick % (travSpan + 1)
	}

	fillStyle := lipgloss.NewStyle().Foreground(fillColor)
	eighths := []string{" ", "▏", "▎", "▍", "▌", "▋", "▊", "▉", "█"}

	var sb strings.Builder
	for i := range cells {
		if known && i == typicalCell {
			sb.WriteString(StyleBold.Render("┃"))
			continue
		}
		if active && !known {
			if i >= travellerStart && i < travellerStart+6 {
				sb.WriteString(fillStyle.Render("▓"))
			} else {
				sb.WriteString(StyleDim.Render("░"))
			}
			continue
		}
		fullCells := filledEighths / 8
		remEighth := filledEighths % 8
		switch {
		case i < fullCells:
			sb.WriteString(fillStyle.Render("█"))
		case i == fullCells && remEighth > 0:
			sb.WriteString(fillStyle.Render(eighths[remEighth]))
		case banded && i >= bandFrom && i < bandTo:
			sb.WriteString(StyleDim.Render("▒"))
		default:
			sb.WriteString(StyleDim.Render("░"))
		}
	}
	return sb.String()
}

// RenderSparkline renders the earlier builds history strip ("▅▆▅▆▃▅▆▁▆").
func RenderSparkline(history []app.HistoryPoint, currentElapsed, typical float64) string {
	if len(history) == 0 {
		return ""
	}
	tallest := max(currentElapsed, max(typical, 1.0))
	for _, pt := range history {
		tallest = max(tallest, float64(pt.Seconds))
	}
	if typical > 0 {
		tallest = min(tallest, max(typical*1.6, currentElapsed))
	}

	bars := []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}
	var sb strings.Builder
	for _, pt := range history {
		sec := float64(pt.Seconds)
		if pt.Current {
			sec = currentElapsed
		}
		idx := int(math.Round(sec/tallest*8.0)) - 1
		idx = clampInt(idx, 0, 7)
		ch := bars[idx]
		style := StyleDim
		switch {
		case pt.Current && github.IsActive(pt.State):
			style = StyleAccentBd
		case pt.State == "success":
			style = StyleOK
		case pt.State == "failure":
			style = StyleBad
		}
		if pt.Current {
			style = style.Bold(true)
		}
		sb.WriteString(style.Render(ch))
	}
	return sb.String()
}

// TimelineRowHit identifies which job row was rendered at a relative Y offset in the timeline.
type TimelineRowHit struct {
	RelY  int
	JobID int64
}

// RenderJobsTimeline renders the time-aligned job bars, now marker, and comparison column.
func RenderJobsTimeline(
	jobs []github.Job,
	est app.EstimateSummary,
	prev app.PreviousSummary,
	selectedJobID int64,
	width, maxRows, scrollY, spinnerIdx int,
) (string, []TimelineRowHit) {
	if width < 30 || len(jobs) == 0 {
		return "", nil
	}

	var skipped, shown []github.Job
	for _, j := range jobs {
		if j.State == "skipped" {
			skipped = append(skipped, j)
		} else {
			shown = append(shown, j)
		}
	}
	if len(skipped) == len(jobs) {
		shown = jobs
		skipped = nil
	}
	skippedLine := len(skipped) > 0 && len(skipped) < len(jobs)

	compared := prev.Ready
	labelCells := clampInt(int(float64(width)*0.22), 14, 28)
	figureCells := 16
	wasCells := 0
	if compared {
		wasCells = 15
	}
	cells := max(8, width-labelCells-figureCells-wasCells-2)
	axis := max(1.0, est.Axis) * 1.04
	step := TickStep(axis, max(3, cells/9))

	cellAt := func(sec float64) int {
		return clampInt(int(math.Round(sec/axis*float64(cells))), 0, cells)
	}
	nowCell := -1
	if est.Active {
		nowCell = clampInt(int(math.Round(min(1.0, est.Elapsed/axis)*float64(cells))), 0, cells-1)
	}

	// Build axis header line.
	axisBuf := make([]rune, cells)
	for i := range axisBuf {
		axisBuf[i] = ' '
	}
	tickCols := make(map[int]bool)
	for t := 0; float64(t) <= axis; t += step {
		col := cellAt(float64(t))
		if col < cells {
			tickCols[col] = true
		}
		lbl := FormatTick(t)
		startCol := col
		if t > 0 {
			startCol = col - len(lbl)/2
		}
		startCol = clampInt(startCol, 0, max(0, cells-len(lbl)))
		for i, r := range lbl {
			if startCol+i < cells {
				axisBuf[startCol+i] = r
			}
		}
	}
	axisStr := StyleDim.Render(string(axisBuf))
	if est.Active && nowCell >= 0 {
		// Overlay "now" badge on axis line.
		nowStart := clampInt(nowCell-1, 0, max(0, cells-3))
		left := string(axisBuf[:nowStart])
		right := ""
		if nowStart+3 < cells {
			right = string(axisBuf[nowStart+3:])
		}
		axisStr = StyleDim.Render(left) + StyleSelected.Render("now") + StyleDim.Render(right)
	}

	wasHeader := ""
	if compared {
		wasHeader = " " + PadRight(StyleDim.Render(TruncateText("before, "+prev.Branch, wasCells)), wasCells)
	}
	headerLine := strings.Repeat(" ", labelCells) + axisStr + strings.Repeat(" ", figureCells+1) + wasHeader

	// Scrollable job rows.
	bodyCap := max(1, maxRows-1)
	if skippedLine {
		bodyCap = max(1, bodyCap-1)
	}
	if scrollY > max(0, len(shown)-bodyCap) {
		scrollY = max(0, len(shown)-bodyCap)
	}
	endIdx := min(len(shown), scrollY+bodyCap)

	var out strings.Builder
	out.WriteString(headerLine)
	var hits []TimelineRowHit

	for idx := scrollY; idx < endIdx; idx++ {
		job := shown[idx]
		out.WriteByte('\n')
		hits = append(hits, TimelineRowHit{RelY: 1 + (idx - scrollY), JobID: job.ID})

		current := job.ID == selectedJobID
		marker := " "
		if current {
			marker = StyleAccentBd.Render("▎")
		}
		icon := StatusIcon(job.State, spinnerIdx)

		nameMax := max(4, labelCells-4)
		namePart := TruncateText(job.Name, nameMax)
		nameStyled := StyleText.Render(namePart)
		if job.State == "skipped" || job.State == "pending" {
			nameStyled = StyleDim.Render(namePart)
		} else if current {
			nameStyled = StyleBold.Render(namePart)
		}
		wfPart := ""
		if job.Workflow != "" {
			rem := nameMax - lipgloss.Width(namePart)
			if rem > 3 {
				wfPart = " " + StyleDim.Render(TruncateText(job.Workflow, rem-1))
			}
		}
		label := marker + icon + " " + PadRight(nameStyled+wfPart, labelCells-3)

		// Bar cells.
		jf, hasJF := est.Jobs[job.Key]
		was, hasWas := prev.Jobs[job.Key]
		started := job.Start >= 0 && job.State != "skipped"
		running := job.State == "running"
		waiting := job.State == "queued" || job.State == "pending"

		fromSec := job.Start
		if !started && hasJF && jf.Start >= 0 {
			fromSec = jf.Start
		}
		untilSec := job.End
		if running {
			untilSec = est.Elapsed
		}
		forecastShown := est.Active && hasJF && jf.End > 0 && jf.Typical >= 0 && (running || waiting)

		actualStart, actualEnd := -1, -1
		if started {
			actualStart = cellAt(job.Start)
			actualEnd = max(actualStart+1, cellAt(untilSec))
		}
		fcStart, fcEnd, slowEnd := -1, -1, -1
		if forecastShown {
			s := max(fromSec, 0.0)
			if running {
				s = est.Elapsed
			}
			fcStart = cellAt(s)
			fcEnd = max(fcStart, cellAt(jf.End))
			if jf.High > jf.End {
				slowEnd = cellAt(jf.High)
			}
		}
		wasStart, wasEnd := -1, -1
		if compared && hasWas && was.ThenEnd > 0 {
			wasStart = cellAt(was.ThenStart)
			wasEnd = max(wasStart+1, cellAt(was.ThenEnd))
		}

		actualColor := StateColor(job.State)
		if running {
			actualColor = ColorAccent
		}
		actualStyle := lipgloss.NewStyle().Foreground(actualColor)
		wasStyle := StyleDim
		if hasWas && was.ThenState == "failure" {
			wasStyle = StyleBad
		}

		var bar strings.Builder
		for c := range cells {
			if est.Active && c == nowCell && (c < actualStart || c >= actualEnd) {
				bar.WriteString(StyleBold.Render("│"))
				continue
			}
			switch {
			case c >= actualStart && c < actualEnd:
				bar.WriteString(actualStyle.Render("█"))
			case c >= fcStart && c < fcEnd:
				bar.WriteString(StyleAccent.Render("▒"))
			case c >= fcEnd && c < slowEnd:
				bar.WriteString(StyleAccent.Render("╌"))
			case c >= wasStart && c < wasEnd:
				bar.WriteString(wasStyle.Render("▁"))
			case tickCols[c]:
				bar.WriteString(StyleDim.Render("┆"))
			default:
				bar.WriteByte(' ')
			}
		}

		// Duration figure.
		usualSuffix := ""
		if hasJF && jf.Typical >= 0 && est.Active {
			usualSuffix = " / ~" + FormatDuration(jf.Typical)
		}
		var figText string
		figStyle := StyleDim
		switch {
		case running:
			figText = FormatDuration(est.Elapsed-job.Start) + usualSuffix
			if hasJF && jf.Late {
				figStyle = StyleWarn
			} else {
				figStyle = StyleAccent
			}
		case job.State == "pending":
			if hasJF && jf.Typical >= 0 {
				figText = "~" + FormatDuration(jf.Typical)
			}
		case job.State == "queued":
			figText = "queued" + usualSuffix
		case job.State == "skipped":
			figText = "skipped"
		case started:
			figText = FormatDuration(job.End - job.Start)
		}
		figCol := " " + PadRight(figStyle.Render(TruncateText(figText, figureCells-1)), figureCells-1)

		// Previous comparison column.
		wasCol := ""
		if compared {
			var wasText string
			wasColStyle := StyleDim
			switch was.Verdict {
			case "broke":
				wasColStyle = StyleBad
				if was.Then >= 0 {
					wasText = "passed, " + FormatDuration(was.Then)
				} else {
					wasText = "broke"
				}
			case "fixed":
				wasColStyle = StyleOK
				wasText = "failed then"
			case "new":
				wasText = "new"
			case "slower":
				wasColStyle = StyleWarn
				wasText = "▲ " + FormatDuration(was.Then)
			case "faster":
				wasColStyle = StyleOK
				wasText = "▼ " + FormatDuration(was.Then)
			default:
				if was.Then >= 0 {
					wasText = FormatDuration(was.Then)
				} else if was.ThenState == "skipped" {
					wasText = "skipped"
				}
			}
			wasCol = " " + PadRight(wasColStyle.Render(TruncateText(wasText, wasCells)), wasCells)
		}

		out.WriteString(label)
		out.WriteString(bar.String())
		out.WriteString(figCol)
		out.WriteString(wasCol)
	}

	if skippedLine {
		names := make([]string, 0, len(skipped))
		for _, s := range skipped {
			names = append(names, s.Name)
		}
		out.WriteByte('\n')
		out.WriteString(" " + StyleDim.Render(TruncateText("⊘ skipped: "+strings.Join(names, ", "), width-2)))
	}
	return out.String(), hits
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
