package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func fileStatusGlyph(status string) (string, lipgloss.Style) {
	switch status {
	case "added":
		return "+", StyleOK
	case "removed":
		return "-", StyleBad
	case "renamed":
		return "→", StyleInfo
	default:
		return "~", StyleWarn
	}
}

type diffVisualRow struct {
	patchIdx int
	rendered string
}

// renderDiffFilesPanel renders the PR overview + changed files list on the left of the Diff view.
// Index -1 represents the PR Description ("Overview"), and 0..N-1 represent PR files.
func (m *Model) renderDiffFilesPanel(rect Rect, p github.PRPipeline, files []github.PRFile, hits *[]Hitbox) string {
	innerW := max(10, rect.W-2)
	innerH := max(1, rect.H-2)
	c := m.ctrl

	corner := ""
	if len(files) > 0 {
		corner = fmt.Sprintf("%d files", len(files))
	}

	if c.PRFilesLoading && len(files) == 0 {
		body := strings.Repeat("\n", max(0, innerH/2-1)) + "  " + StyleDim.Render("loading files…")
		*hits = append(*hits, Hitbox{Rect: rect, Action: HitFocusPanel, StrVal: "steps"})
		return RenderPanel("files", "", corner, ColorDim, rect.W, rect.H, m.focusPanel == "steps", nil, body)
	}
	if c.PRFilesError != "" && len(files) == 0 {
		body := "  " + StyleBad.Render(TruncateText(c.PRFilesError, innerW-4))
		*hits = append(*hits, Hitbox{Rect: rect, Action: HitFocusPanel, StrVal: "steps"})
		return RenderPanel("files", "", corner, ColorDim, rect.W, rect.H, m.focusPanel == "steps", nil, body)
	}

	// Build virtual item list: item 0 = Overview (-1), items 1..N = files[0..N-1].
	totalItems := 1 + len(files)
	selVisual := clampInt(m.diffFileIdx+1, 0, totalItems-1)
	if selVisual < m.diffFilesScroll {
		m.diffFilesScroll = selVisual
	} else if selVisual >= m.diffFilesScroll+innerH {
		m.diffFilesScroll = selVisual - innerH + 1
	}
	m.diffFilesScroll = clampInt(m.diffFilesScroll, 0, max(0, totalItems-innerH))

	var lines []string
	endIdx := min(totalItems, m.diffFilesScroll+innerH)
	for vi := m.diffFilesScroll; vi < endIdx; vi++ {
		fileIdx := vi - 1
		current := fileIdx == m.diffFileIdx
		marker := " "
		if current {
			marker = StyleAccentBd.Render("▎")
		}

		var row string
		if fileIdx == -1 {
			lbl := "overview · description"
			lblStyle := StyleText
			if current {
				lblStyle = StyleBold
			}
			row = marker + StyleInfo.Render("i") + " " + lblStyle.Render(TruncateText(lbl, innerW-4))
		} else {
			f := files[fileIdx]
			glyph, gStyle := fileStatusGlyph(f.Status)
			stat := fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)
			statStyled := StyleOK.Render(fmt.Sprintf("+%d", f.Additions)) + " " + StyleBad.Render(fmt.Sprintf("-%d", f.Deletions))
			nameMax := max(4, innerW-lipgloss.Width(stat)-5)
			nameTrunc := TruncateText(f.Filename, nameMax)
			nStyle := StyleText
			if current {
				nStyle = StyleBold
			}
			gap := max(1, innerW-3-lipgloss.Width(nameTrunc)-lipgloss.Width(stat)-1)
			row = marker + gStyle.Render(glyph) + " " + nStyle.Render(nameTrunc) + strings.Repeat(" ", gap) + statStyled
		}
		lines = append(lines, row)
		*hits = append(*hits, Hitbox{
			Rect:   Rect{X: rect.X + 1, Y: rect.Y + 1 + len(lines) - 1, W: innerW, H: 1},
			Action: HitSelectDiffFile,
			IntVal: int64(fileIdx),
		})
	}
	// Fallback hitbox so clicking empty area inside files panel focuses it.
	*hits = append(*hits, Hitbox{Rect: rect, Action: HitFocusPanel, StrVal: "steps"})
	return RenderPanel("files", fmt.Sprintf("#%d", p.PR.Number), corner, ColorDim, rect.W, rect.H, m.focusPanel == "steps", nil, strings.Join(lines, "\n"))
}

// diffSelectionTarget computes the GitHub inline comment target (path, side, startLine, line) for the active cursor/range.
func (m *Model) diffSelectionTarget(p github.PRPipeline, files []github.PRFile) (github.PRComment, bool) {
	if m.diffFileIdx < 0 || m.diffFileIdx >= len(files) {
		return github.PRComment{}, false
	}
	f := files[m.diffFileIdx]
	patchLines := github.ParsePatchLines(f.Patch)
	if len(patchLines) == 0 {
		return github.PRComment{}, false
	}
	curIdx := clampInt(m.diffCursorIdx, 0, len(patchLines)-1)
	side, endLine, ok := patchLines[curIdx].CommentTarget()
	if !ok {
		return github.PRComment{}, false
	}

	startLine := 0
	startSide := ""
	if m.diffAnchorIdx >= 0 && m.diffAnchorIdx < len(patchLines) && m.diffAnchorIdx != curIdx {
		lo := min(m.diffAnchorIdx, curIdx)
		hi := max(m.diffAnchorIdx, curIdx)
		sSide, sLine, sOK := patchLines[lo].CommentTarget()
		eSide, eLine, eOK := patchLines[hi].CommentTarget()
		if sOK && eOK && sSide == eSide {
			startLine = sLine
			startSide = sSide
			endLine = eLine
			side = eSide
		}
	}
	return github.PRComment{
		Path:      f.Filename,
		Side:      side,
		Line:      endLine,
		StartSide: startSide,
		StartLine: startLine,
		Draft:     true,
	}, true
}

// currentDiffThread returns the GraphQL review thread comment covering the active diff cursor line, if any.
func (m *Model) currentDiffThread(p github.PRPipeline, files []github.PRFile) (github.PRComment, bool) {
	if m.diffFileIdx < 0 || m.diffFileIdx >= len(files) {
		return github.PRComment{}, false
	}
	f := files[m.diffFileIdx]
	patchLines := github.ParsePatchLines(f.Patch)
	if len(patchLines) == 0 {
		return github.PRComment{}, false
	}
	curIdx := clampInt(m.diffCursorIdx, 0, len(patchLines)-1)
	side, lineNum, ok := patchLines[curIdx].CommentTarget()
	if !ok {
		return github.PRComment{}, false
	}

	var resolvedMatch github.PRComment
	hasResolved := false
	for _, cm := range m.ctrl.PRComments(p.PR.Number) {
		if cm.Path != f.Filename || cm.ThreadID == "" {
			continue
		}
		cmSide := cm.Side
		if cmSide == "" {
			cmSide = "RIGHT"
		}
		if cmSide != side {
			continue
		}
		matches := cm.Line == lineNum || (cm.StartLine > 0 && lineNum >= cm.StartLine && lineNum <= cm.Line)
		if !matches {
			continue
		}
		if !cm.Resolved {
			return cm, true
		}
		if !hasResolved {
			resolvedMatch = cm
			hasResolved = true
		}
	}
	return resolvedMatch, hasResolved
}

// renderDiffBodyPanel renders either the PR Description (when diffFileIdx == -1) or the colorized unified diff.
func (m *Model) renderDiffBodyPanel(rect Rect, p github.PRPipeline, files []github.PRFile, hits *[]Hitbox) string {
	innerW := max(10, rect.W-2)
	innerH := max(3, rect.H-2)
	c := m.ctrl

	// Action bar line.
	var actionItems []struct {
		text   string
		action HitAction
	}
	actionItems = append(actionItems, struct {
		text   string
		action HitAction
	}{RenderKeycap("d", "back", true), HitTogglePRDiff})

	if target, ok := m.diffSelectionTarget(p, files); ok && p.PR.State == "open" && !p.PR.Merged {
		commentLbl := fmt.Sprintf("comment L%d", target.Line)
		if target.StartLine > 0 && target.StartLine != target.Line {
			commentLbl = fmt.Sprintf("comment L%d-%d", target.StartLine, target.Line)
		}
		actionItems = append(actionItems,
			struct {
				text   string
				action HitAction
			}{RenderKeycap("i", commentLbl, false), HitOpenInlineComment},
			struct {
				text   string
				action HitAction
			}{RenderToggle("V", "range", m.diffAnchorIdx >= 0, true), HitToggleDiffRange},
		)
	}
	if th, ok := m.currentDiffThread(p, files); ok && p.PR.State == "open" && !p.PR.Merged {
		resLbl := "resolve"
		if th.Resolved {
			resLbl = "unresolve"
		}
		actionItems = append(actionItems, struct {
			text   string
			action HitAction
		}{RenderToggle("x", resLbl, th.Resolved, true), HitToggleResolveThread})
	}

	if p.PR.State == "open" && !p.PR.Merged {
		reviewLbl := "review"
		if drafts := m.draftComments[p.PR.Number]; len(drafts) > 0 {
			reviewLbl = fmt.Sprintf("review(%d)", len(drafts))
		}
		if p.PR.Mergeable == "CONFLICTING" {
			actionItems = append(actionItems, struct {
				text   string
				action HitAction
			}{RenderKeycap("X", "resolve", false), HitOpenConflictModal})
		} else if p.PR.IsBehind() {
			actionItems = append(actionItems, struct {
				text   string
				action HitAction
			}{RenderKeycap("U", "update", false), HitOpenUpdateBranchModal})
		}
		actionItems = append(actionItems,
			struct {
				text   string
				action HitAction
			}{RenderKeycap("A", reviewLbl, false), HitOpenReviewModal},
			struct {
				text   string
				action HitAction
			}{RenderKeycap("M", "merge", p.PR.Mergeable != "CONFLICTING"), HitOpenMergeModal},
		)
	}

	actionItems = append(actionItems,
		struct {
			text   string
			action HitAction
		}{RenderToggle("w", "wrap", m.wrap, true), HitToggleWrap},
		struct {
			text   string
			action HitAction
		}{RenderKeycap("o", "github", false), HitOpenGitHub},
	)
	var barBuf strings.Builder
	bx := rect.X + 1
	for _, it := range actionItems {
		w := lipgloss.Width(it.text)
		if bx-rect.X-1+w > innerW && bx > rect.X+1 {
			break
		}
		*hits = append(*hits, Hitbox{Rect: Rect{X: bx, Y: rect.Y + 1, W: w, H: 1}, Action: it.action})
		barBuf.WriteString(it.text)
		barBuf.WriteByte(' ')
		bx += w + 1
	}

	viewH := max(1, innerH-1)
	var vRows []diffVisualRow
	var note, corner string

	if m.diffFileIdx < 0 || m.diffFileIdx >= len(files) {
		note = "overview"
		if p.PR.ChangedFiles > 0 {
			corner = fmt.Sprintf("+%d -%d", p.PR.Additions, p.PR.Deletions)
		}
		for _, l := range m.buildPROverviewLines(p, innerW) {
			vRows = append(vRows, diffVisualRow{patchIdx: -1, rendered: l})
		}
		m.lastPatchLen = 0
	} else {
		f := files[m.diffFileIdx]
		note = f.Filename
		corner = fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)
		if c.PRFilesLoading {
			vRows = []diffVisualRow{
				{patchIdx: -1, rendered: ""},
				{patchIdx: -1, rendered: "  " + StyleDim.Render("loading patch…")},
			}
			m.lastPatchLen = 0
		} else {
			vRows = m.buildFilePatchVisualRows(p, f, innerW)
		}
	}

	m.lastDiffRows = len(vRows)
	m.lastDiffViewH = viewH
	m.diffScroll = clampInt(m.diffScroll, 0, max(0, len(vRows)-viewH))

	endRow := min(len(vRows), m.diffScroll+viewH)
	visible := make([]string, 0, 1+(endRow-m.diffScroll))
	visible = append(visible, barBuf.String())
	for idx := m.diffScroll; idx < endRow; idx++ {
		visible = append(visible, vRows[idx].rendered)
		if vRows[idx].patchIdx >= 0 {
			*hits = append(*hits, Hitbox{
				Rect:   Rect{X: rect.X + 1, Y: rect.Y + 1 + len(visible) - 1, W: innerW, H: 1},
				Action: HitSelectDiffLine,
				IntVal: int64(vRows[idx].patchIdx),
			})
		}
	}
	*hits = append(*hits, Hitbox{Rect: rect, Action: HitFocusPanel, StrVal: "log"})
	return RenderPanel("diff", note, corner, ColorDim, rect.W, rect.H, m.focusPanel == "log", nil, strings.Join(visible, "\n"))
}

func (m *Model) buildPROverviewLines(p github.PRPipeline, width int) []string {
	var lines []string
	lines = append(lines, " "+StyleBold.Render(p.PR.Title))
	meta := fmt.Sprintf(" #%d · %s → %s · author: %s · state: %s", p.PR.Number, p.PR.HeadRef, p.PR.BaseRef, p.PR.Author, p.PR.LifecycleState())
	lines = append(lines, StyleDim.Render(TruncateText(meta, width-1)))
	if p.PR.Mergeable != "" || p.PR.ReviewDecision != "" {
		statusLine := fmt.Sprintf(" mergeable: %s · review: %s", p.PR.Mergeable, p.PR.ReviewDecision)
		stStyle := StyleDim
		if p.PR.Mergeable == "CONFLICTING" {
			stStyle = StyleBadBd
		} else if p.PR.ReviewDecision == "APPROVED" {
			stStyle = StyleOK
		}
		lines = append(lines, stStyle.Render(TruncateText(statusLine, width-1)))
	}
	lines = append(lines, StyleDim.Render(strings.Repeat("─", width)))

	body := strings.TrimSpace(p.PR.Body)
	if body == "" {
		lines = append(lines, " "+StyleDim.Render("(no description provided)"))
		return lines
	}
	textW := max(10, width-2)
	for _, raw := range strings.Split(strings.ReplaceAll(body, "\r", ""), "\n") {
		if m.wrap {
			for _, seg := range wrapPlain(raw, textW) {
				lines = append(lines, " "+seg)
			}
		} else {
			lines = append(lines, " "+ansi.Truncate(raw, textW, "…"))
		}
	}
	return lines
}

func (m *Model) buildFilePatchVisualRows(p github.PRPipeline, f github.PRFile, width int) []diffVisualRow {
	var rows []diffVisualRow
	hdr := fmt.Sprintf(" %s (%s)  +%d -%d", f.Filename, f.Status, f.Additions, f.Deletions)
	if f.PreviousFilename != "" {
		hdr = fmt.Sprintf(" %s → %s (%s)  +%d -%d", f.PreviousFilename, f.Filename, f.Status, f.Additions, f.Deletions)
	}
	rows = append(rows,
		diffVisualRow{patchIdx: -1, rendered: StyleBold.Render(TruncateText(hdr, width-1))},
		diffVisualRow{patchIdx: -1, rendered: StyleDim.Render(strings.Repeat("─", width))},
	)

	patchLines := github.ParsePatchLines(f.Patch)
	m.lastPatchLen = len(patchLines)
	if len(patchLines) == 0 {
		rows = append(rows, diffVisualRow{
			patchIdx: -1,
			rendered: " " + StyleDim.Render("(binary file or diff too large to display inline; press [o] to view on GitHub)"),
		})
		return rows
	}

	m.diffCursorIdx = clampInt(m.diffCursorIdx, 0, len(patchLines)-1)

	// Index existing & draft comments for this file by (side, line).
	type commentKey struct {
		side string
		line int
	}
	commentsByLine := make(map[commentKey][]github.PRComment)
	for _, cm := range m.ctrl.PRComments(p.PR.Number) {
		if cm.Path == f.Filename {
			side := cm.Side
			if side == "" {
				side = "RIGHT"
			}
			commentsByLine[commentKey{side: side, line: cm.Line}] = append(commentsByLine[commentKey{side: side, line: cm.Line}], cm)
		}
	}
	for _, cm := range m.draftComments[p.PR.Number] {
		if cm.Path == f.Filename {
			side := cm.Side
			if side == "" {
				side = "RIGHT"
			}
			commentsByLine[commentKey{side: side, line: cm.Line}] = append(commentsByLine[commentKey{side: side, line: cm.Line}], cm)
		}
	}

	rangeLo, rangeHi := -1, -1
	if m.diffAnchorIdx >= 0 && m.diffAnchorIdx < len(patchLines) {
		rangeLo = min(m.diffAnchorIdx, m.diffCursorIdx)
		rangeHi = max(m.diffAnchorIdx, m.diffCursorIdx)
	}

	const gutterW = 11 // "▸ 123  124 "
	textW := max(10, width-gutterW-1)
	cursorVisualStart := -1

	for pi, pl := range patchLines {
		isCursor := m.focusPanel == "log" && pi == m.diffCursorIdx
		inRange := rangeLo >= 0 && pi >= rangeLo && pi <= rangeHi

		marker := " "
		if isCursor {
			marker = StyleAccentBd.Render("▸")
			cursorVisualStart = len(rows)
		} else if inRange {
			marker = StyleInfo.Render("┃")
		}

		oldStr := "    "
		if pl.OldLine > 0 {
			oldStr = fmt.Sprintf("%4d", pl.OldLine)
		}
		newStr := "    "
		if pl.NewLine > 0 {
			newStr = fmt.Sprintf("%4d", pl.NewLine)
		}
		gutter := marker + StyleDim.Render(oldStr+" "+newStr+" ")
		if isCursor {
			gutter = marker + StyleAccent.Render(oldStr+" "+newStr+" ")
		}

		style := StyleText
		switch pl.Kind {
		case "hunk":
			style = StyleInfo
		case "add":
			style = StyleOK
		case "del":
			style = StyleBad
		case "meta":
			style = StyleDim
		}
		if isCursor {
			style = style.Bold(true)
		}

		var wrapped []string
		if m.wrap {
			wrapped = wrapPlain(pl.Text, textW)
		} else {
			wrapped = []string{ansi.Truncate(pl.Text, textW, "…")}
		}
		for wi, seg := range wrapped {
			g := gutter
			if wi > 0 {
				g = strings.Repeat(" ", gutterW)
			}
			rows = append(rows, diffVisualRow{
				patchIdx: pi,
				rendered: g + style.Render(seg),
			})
		}

		if side, lineNum, ok := pl.CommentTarget(); ok {
			for _, cm := range commentsByLine[commentKey{side: side, line: lineNum}] {
				lineTag := fmt.Sprintf("L%d", cm.Line)
				if cm.StartLine > 0 && cm.StartLine != cm.Line {
					lineTag = fmt.Sprintf("L%d-%d", cm.StartLine, cm.Line)
				}
				var prefix string
				cStyle := StyleInfo
				if cm.Draft {
					prefix = fmt.Sprintf("✎ [draft %s]: ", lineTag)
					cStyle = StyleAccent
				} else if cm.Resolved {
					prefix = fmt.Sprintf("✓ [resolved] @%s (%s): ", cm.Author, lineTag)
					cStyle = StyleDim
				} else {
					prefix = fmt.Sprintf("💬 @%s (%s): ", cm.Author, lineTag)
				}
				cBody := strings.ReplaceAll(strings.TrimSpace(cm.Body), "\n", " ")
				lineText := TruncateText(prefix+cBody, textW)
				rows = append(rows, diffVisualRow{
					patchIdx: pi,
					rendered: strings.Repeat(" ", gutterW) + cStyle.Render(lineText),
				})
			}
		}
	}

	if m.ensureCursorVisible && cursorVisualStart >= 0 {
		m.ensureCursorVisible = false
		if cursorVisualStart < m.diffScroll {
			m.diffScroll = cursorVisualStart
		} else if cursorVisualStart >= m.diffScroll+m.lastDiffViewH && m.lastDiffViewH > 0 {
			m.diffScroll = cursorVisualStart - m.lastDiffViewH + 1
		}
	}
	return rows
}
