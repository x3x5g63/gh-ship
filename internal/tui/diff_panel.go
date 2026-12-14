package tui

import (
	"fmt"
	"path"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/x3x5g63/gh-ship/internal/github"
	"github.com/x3x5g63/gh-ship/internal/tui/syntax"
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

type fileTreeRow struct {
	isDir   bool
	dirName string
	fileIdx int
	inDir   bool
}

func buildFileTreeRows(files []github.PRFile) []fileTreeRow {
	rows := []fileTreeRow{{fileIdx: -1}}
	type dirGroup struct {
		dir     string
		indices []int
	}
	var order []string
	groups := make(map[string]*dirGroup)
	for i, f := range files {
		d := path.Dir(f.Filename)
		if _, ok := groups[d]; !ok {
			order = append(order, d)
			groups[d] = &dirGroup{dir: d}
		}
		groups[d].indices = append(groups[d].indices, i)
	}
	for _, d := range order {
		g := groups[d]
		if d == "." {
			for _, idx := range g.indices {
				rows = append(rows, fileTreeRow{fileIdx: idx})
			}
			continue
		}
		rows = append(rows, fileTreeRow{isDir: true, dirName: d})
		for _, idx := range g.indices {
			rows = append(rows, fileTreeRow{fileIdx: idx, inDir: true})
		}
	}
	return rows
}

// renderDiffFilesPanel renders the PR overview + directory-grouped changed files tree.
// Index -1 represents the PR Description ("Overview"), and 0..N-1 represent PR files.
func (m *Model) renderDiffFilesPanel(rect Rect, p github.PRPipeline, files []github.PRFile, hits *[]Hitbox) string {
	innerW := max(10, rect.W-2)
	innerH := max(1, rect.H-2)
	c := m.ctrl

	detail, hasDetail := c.PRDetail(p.PR.Number)
	viewedCount := 0
	if hasDetail {
		for _, f := range files {
			if detail.ViewedFiles[f.Filename] == "VIEWED" {
				viewedCount++
			}
		}
	}

	corner := ""
	if len(files) > 0 {
		if hasDetail && len(detail.ViewedFiles) > 0 {
			corner = fmt.Sprintf("%d/%d viewed", viewedCount, len(files))
		} else {
			corner = fmt.Sprintf("%d files", len(files))
		}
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

	unresolvedByFile := make(map[string]int)
	seenThread := make(map[string]bool)
	for _, cm := range c.PRComments(p.PR.Number) {
		if cm.Resolved || cm.Draft {
			continue
		}
		if cm.ThreadID != "" {
			if seenThread[cm.ThreadID] {
				continue
			}
			seenThread[cm.ThreadID] = true
		}
		unresolvedByFile[cm.Path]++
	}

	treeRows := buildFileTreeRows(files)
	selVisual := 0
	for i, tr := range treeRows {
		if !tr.isDir && tr.fileIdx == m.diffFileIdx {
			selVisual = i
			break
		}
	}
	if selVisual < m.diffFilesScroll {
		m.diffFilesScroll = selVisual
		if selVisual > 0 && treeRows[selVisual-1].isDir {
			m.diffFilesScroll = selVisual - 1
		}
	} else if selVisual >= m.diffFilesScroll+innerH {
		m.diffFilesScroll = selVisual - innerH + 1
	}
	m.diffFilesScroll = clampInt(m.diffFilesScroll, 0, max(0, len(treeRows)-innerH))

	var lines []string
	endIdx := min(len(treeRows), m.diffFilesScroll+innerH)
	for vi := m.diffFilesScroll; vi < endIdx; vi++ {
		tr := treeRows[vi]
		yRow := rect.Y + 1 + len(lines)
		if tr.isDir {
			lines = append(lines, " "+StyleDim.Render("▾ "+TruncateText(tr.dirName, max(4, innerW-4))))
			continue
		}

		current := tr.fileIdx == m.diffFileIdx
		marker := " "
		if current {
			marker = StyleAccentBd.Render("▎")
		}

		if tr.fileIdx == -1 {
			lbl := "overview · description"
			lblStyle := StyleText
			if current {
				lblStyle = StyleBold
			}
			row := marker + StyleInfo.Render("i") + " " + lblStyle.Render(TruncateText(lbl, innerW-4))
			lines = append(lines, row)
			*hits = append(*hits, Hitbox{
				Rect:   Rect{X: rect.X + 1, Y: yRow, W: innerW, H: 1},
				Action: HitSelectDiffFile,
				IntVal: -1,
			})
			continue
		}

		f := files[tr.fileIdx]
		viewed := hasDetail && detail.ViewedFiles[f.Filename] == "VIEWED"
		cb := StyleDim.Render("○")
		if viewed {
			cb = StyleOK.Render("✓")
		}
		glyph, gStyle := fileStatusGlyph(f.Status)

		cmBadge := ""
		if cnt := unresolvedByFile[f.Filename]; cnt > 0 {
			cmBadge = StyleInfo.Render(fmt.Sprintf(" 💬%d", cnt))
		}
		stat := fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)
		statStyled := StyleOK.Render(fmt.Sprintf("+%d", f.Additions)) + " " + StyleBad.Render(fmt.Sprintf("-%d", f.Deletions))
		rightPart := cmBadge
		if innerW >= 24 {
			rightPart += " " + statStyled
		} else if rightPart == "" {
			rightPart = statStyled
		}
		rightW := lipgloss.Width(rightPart)

		dispName := f.Filename
		indent := ""
		if tr.inDir {
			dispName = path.Base(f.Filename)
			indent = " "
		}
		prefixW := 1 + len(indent) + 4 // marker + indent + cb + space + glyph + space
		nameMax := max(4, innerW-prefixW-rightW-1)
		nameTrunc := TruncateText(dispName, nameMax)
		nStyle := StyleText
		if viewed && !current {
			nStyle = StyleDim
		}
		if current {
			nStyle = StyleBold
		}
		left := marker + indent + cb + " " + gStyle.Render(glyph) + " " + nStyle.Render(nameTrunc)
		gap := max(1, innerW-lipgloss.Width(left)-rightW)
		if lipgloss.Width(left)+rightW+1 > innerW && rightW > lipgloss.Width(cmBadge) {
			_ = stat
			rightPart = cmBadge
			rightW = lipgloss.Width(rightPart)
			nameMax = max(4, innerW-prefixW-rightW-1)
			nameTrunc = TruncateText(dispName, nameMax)
			left = marker + indent + cb + " " + gStyle.Render(glyph) + " " + nStyle.Render(nameTrunc)
			gap = max(1, innerW-lipgloss.Width(left)-rightW)
		}
		lines = append(lines, left+strings.Repeat(" ", gap)+rightPart)

		cbX := rect.X + 2 + len(indent)
		*hits = append(*hits,
			Hitbox{Rect: Rect{X: cbX, Y: yRow, W: 2, H: 1}, Action: HitToggleFileViewed, StrVal: f.Filename},
			Hitbox{Rect: Rect{X: rect.X + 1, Y: yRow, W: innerW, H: 1}, Action: HitSelectDiffFile, IntVal: int64(tr.fileIdx)},
		)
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
		if cm.Path != f.Filename || cm.ThreadID == "" || cm.SubjectType == "FILE" {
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

	_, hasTh := m.currentDiffThread(p, files)
	if target, ok := m.diffSelectionTarget(p, files); ok && p.PR.State == "open" && !p.PR.Merged {
		verb := "comment"
		if hasTh {
			verb = "reply"
		}
		commentLbl := fmt.Sprintf("%s L%d", verb, target.Line)
		if target.StartLine > 0 && target.StartLine != target.Line {
			commentLbl = fmt.Sprintf("%s L%d-%d", verb, target.StartLine, target.Line)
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
	if m.diffFileIdx >= 0 && m.diffFileIdx < len(files) {
		viewed := false
		if d, hasD := c.PRDetail(p.PR.Number); hasD {
			viewed = d.ViewedFiles[files[m.diffFileIdx].Filename] == "VIEWED"
		}
		actionItems = append(actionItems, struct {
			text   string
			action HitAction
		}{RenderToggle("s", "viewed", viewed, true), HitToggleFileViewed})
	}

	pendingCount := c.PendingReviewCount(p.PR.Number) + len(m.draftComments[p.PR.Number])
	if p.PR.State == "open" && !p.PR.Merged && (m.tall || pendingCount > 0) {
		reviewLbl := "review"
		if pendingCount > 0 {
			reviewLbl = fmt.Sprintf("review(%d)", pendingCount)
		}
		if m.tall {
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
		}
		actionItems = append(actionItems, struct {
			text   string
			action HitAction
		}{RenderKeycap("A", reviewLbl, false), HitOpenReviewModal})
		if m.tall {
			actionItems = append(actionItems, struct {
				text   string
				action HitAction
			}{RenderKeycap("M", "merge", p.PR.Mergeable != "CONFLICTING"), HitOpenMergeModal})
		}
	}

	splitLbl := "split"
	if m.diffSplit {
		splitLbl = "unified"
	}
	tallLbl := "full diff"
	if m.tall {
		tallLbl = "show pr"
	}
	actionItems = append(actionItems,
		struct {
			text   string
			action HitAction
		}{RenderKeycap("|", splitLbl, false), HitToggleDiffSplit},
		struct {
			text   string
			action HitAction
		}{RenderKeycap("z", tallLbl, false), HitToggleTall},
		struct {
			text   string
			action HitAction
		}{RenderKeycap("c", "copy link", false), HitCopyLink},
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

	if m.diffFileIdx < 0 || m.diffFileIdx >= len(files) {
		for _, l := range m.buildPROverviewLines(p, innerW) {
			vRows = append(vRows, diffVisualRow{patchIdx: -1, rendered: l})
		}
		m.lastPatchLen = 0
	} else {
		f := files[m.diffFileIdx]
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
	detail, hasDetail := c.PRDetail(p.PR.Number)
	return m.renderPRPanelWithTabs(rect, p, detail, hasDetail, m.focusPanel == "log", hits, strings.Join(visible, "\n"))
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
	for _, seg := range RenderMarkdown(body, textW) {
		lines = append(lines, " "+seg)
	}
	return lines
}

type diffCommentKey struct {
	side string
	line int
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

	commentsByLine := make(map[diffCommentKey][]github.PRComment)
	var fileComments []github.PRComment
	for _, cm := range m.ctrl.PRComments(p.PR.Number) {
		if cm.Path == f.Filename {
			if cm.SubjectType == "FILE" {
				fileComments = append(fileComments, cm)
				continue
			}
			side := cm.Side
			if side == "" {
				side = "RIGHT"
			}
			commentsByLine[diffCommentKey{side: side, line: cm.Line}] = append(commentsByLine[diffCommentKey{side: side, line: cm.Line}], cm)
		}
	}
	if len(fileComments) > 0 {
		for _, cm := range fileComments {
			cBody := strings.ReplaceAll(strings.TrimSpace(cm.Body), "\n", " ")
			cStyle := StyleInfo
			prefix := fmt.Sprintf("💬 @%s [file]: ", cm.Author)
			if cm.Resolved {
				cStyle = StyleDim
				prefix = fmt.Sprintf("✓ [resolved] @%s [file]: ", cm.Author)
			}
			rows = append(rows, diffVisualRow{
				patchIdx: -1,
				rendered: " " + cStyle.Render(TruncateText(prefix+cBody, max(12, width-4))),
			})
		}
	}
	for _, cm := range m.draftComments[p.PR.Number] {
		if cm.Path == f.Filename {
			side := cm.Side
			if side == "" {
				side = "RIGHT"
			}
			commentsByLine[diffCommentKey{side: side, line: cm.Line}] = append(commentsByLine[diffCommentKey{side: side, line: cm.Line}], cm)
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

	var codeLines [][]syntax.Token
	if m.diffHighlighter != nil {
		var codeBuf strings.Builder
		for _, pl := range patchLines {
			if pl.Kind == "add" || pl.Kind == "del" || pl.Kind == "ctx" {
				txt := pl.Text
				if len(txt) > 0 && (txt[0] == '+' || txt[0] == '-' || txt[0] == ' ') {
					txt = txt[1:]
				}
				codeBuf.WriteString(txt)
			}
			codeBuf.WriteByte('\n')
		}
		codeLines = m.diffHighlighter.Lines(f.Filename, codeBuf.String())
	}

	if m.diffSplit && width >= 62 {
		return m.buildSplitPatchVisualRows(p, f, patchLines, codeLines, commentsByLine, rangeLo, rangeHi, width)
	}

	for pi, pl := range patchLines {
		isCursor := m.focusPanel == "log" && pi == m.diffCursorIdx
		inRange := rangeLo >= 0 && pi >= rangeLo && pi <= rangeHi

		marker := " "
		if isCursor {
			marker = StyleAccentBd.Render("▎")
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

		for wi, seg := range wrapPlain(pl.Text, textW) {
			g := gutter
			if wi > 0 {
				g = strings.Repeat(" ", gutterW)
			}
			renderedSeg := style.Render(seg)
			if wi == 0 && len(wrapPlain(pl.Text, textW)) == 1 && pi < len(codeLines) && (pl.Kind == "add" || pl.Kind == "del" || pl.Kind == "ctx") && len(pl.Text) > 0 {
				prefix := pl.Text[:1]
				if len(codeLines[pi]) > 0 {
					renderedSeg = style.Render(prefix) + syntax.RenderLine(codeLines[pi], style)
				}
			}
			rows = append(rows, diffVisualRow{
				patchIdx: pi,
				rendered: g + renderedSeg,
			})
		}

		if side, lineNum, ok := pl.CommentTarget(); ok {
			if group := commentsByLine[diffCommentKey{side: side, line: lineNum}]; len(group) > 0 {
				rows = append(rows, renderInlineThreadCards(pi, gutterW, textW, group)...)
			}
		}
		if isCursor && m.inlineModalOpen && m.prTab == PRTabFiles {
			rows = append(rows, m.renderInlineComposeRows(pi, gutterW, textW)...)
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

func (m *Model) buildSplitPatchVisualRows(
	_ github.PRPipeline,
	_ github.PRFile,
	patchLines []github.PatchLine,
	codeLines [][]syntax.Token,
	commentsByLine map[diffCommentKey][]github.PRComment,
	rangeLo, rangeHi, width int,
) []diffVisualRow {
	type pair struct{ left, right int }
	var pairs []pair
	var dels, adds []int
	flush := func() {
		n := max(len(dels), len(adds))
		for i := 0; i < n; i++ {
			pr := pair{left: -1, right: -1}
			if i < len(dels) {
				pr.left = dels[i]
			}
			if i < len(adds) {
				pr.right = adds[i]
			}
			pairs = append(pairs, pr)
		}
		dels, adds = nil, nil
	}
	for i, pl := range patchLines {
		switch pl.Kind {
		case "del":
			if len(adds) > 0 {
				flush()
			}
			dels = append(dels, i)
		case "add":
			adds = append(adds, i)
		default:
			flush()
			pairs = append(pairs, pair{left: i, right: i})
		}
	}
	flush()

	colW := max(20, (width-1)/2)
	const halfGutter = 7 // "▎ 1234 "
	codeW := max(8, colW-halfGutter)
	var rows []diffVisualRow
	cursorVisualStart := -1

	renderSide := func(pi int, expectRight bool) string {
		if pi < 0 || pi >= len(patchLines) {
			return strings.Repeat(" ", colW)
		}
		pl := patchLines[pi]
		isCursor := m.focusPanel == "log" && pi == m.diffCursorIdx
		marker := " "
		if isCursor {
			marker = StyleAccentBd.Render("▎")
		} else if rangeLo >= 0 && pi >= rangeLo && pi <= rangeHi {
			marker = StyleInfo.Render("┃")
		}
		ln := pl.OldLine
		if expectRight {
			ln = pl.NewLine
		}
		numStr := "    "
		if ln > 0 {
			numStr = fmt.Sprintf("%4d", ln)
		}
		g := marker + StyleDim.Render(numStr+" ")
		if isCursor {
			g = marker + StyleAccent.Render(numStr+" ")
		}
		style := StyleText
		switch pl.Kind {
		case "add":
			style = StyleOK
		case "del":
			style = StyleBad
		}
		if isCursor {
			style = style.Bold(true)
		}
		txt := TruncateText(pl.Text, codeW)
		rendered := style.Render(txt)
		if pi < len(codeLines) && len(codeLines[pi]) > 0 && len(pl.Text) > 0 && lipgloss.Width(pl.Text) <= codeW {
			rendered = style.Render(pl.Text[:1]) + syntax.RenderLine(codeLines[pi], style)
		}
		return PadRight(g+rendered, colW)
	}

	for _, pr := range pairs {
		leadIdx := pr.right
		if leadIdx < 0 {
			leadIdx = pr.left
		}
		if m.focusPanel == "log" && (pr.left == m.diffCursorIdx || pr.right == m.diffCursorIdx) {
			cursorVisualStart = len(rows)
		}
		if pr.left == pr.right && pr.left >= 0 {
			pl := patchLines[pr.left]
			if pl.Kind == "hunk" || pl.Kind == "meta" {
				style := StyleInfo
				if pl.Kind == "meta" {
					style = StyleDim
				}
				rows = append(rows, diffVisualRow{
					patchIdx: pr.left,
					rendered: " " + style.Render(TruncateText(pl.Text, max(10, width-2))),
				})
				continue
			}
		}
		lineStr := renderSide(pr.left, false) + StyleDim.Render("│") + renderSide(pr.right, true)
		rows = append(rows, diffVisualRow{patchIdx: leadIdx, rendered: lineStr})

		if pr.left >= 0 && pr.left != pr.right {
			if side, lineNum, ok := patchLines[pr.left].CommentTarget(); ok {
				if group := commentsByLine[diffCommentKey{side: side, line: lineNum}]; len(group) > 0 {
					rows = append(rows, renderInlineThreadCards(pr.left, 2, max(24, width-6), group)...)
				}
			}
		}
		if pr.right >= 0 {
			if side, lineNum, ok := patchLines[pr.right].CommentTarget(); ok {
				if group := commentsByLine[diffCommentKey{side: side, line: lineNum}]; len(group) > 0 {
					rows = append(rows, renderInlineThreadCards(pr.right, 2, max(24, width-6), group)...)
				}
			}
		}

		if m.inlineModalOpen && m.prTab == PRTabFiles && (pr.left == m.diffCursorIdx || pr.right == m.diffCursorIdx) {
			rows = append(rows, m.renderInlineComposeRows(leadIdx, 2, max(24, width-6))...)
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

func renderInlineThreadCards(patchIdx, gutterW, textW int, comments []github.PRComment) []diffVisualRow {
	var rows []diffVisualRow
	indent := strings.Repeat(" ", gutterW)
	cardW := clampInt(textW, 24, 84)
	seenThread := make(map[string]bool)

	for _, cm := range comments {
		cBody := strings.ReplaceAll(strings.TrimSpace(cm.Body), "\n", " ")
		isReply := cm.ThreadID != "" && seenThread[cm.ThreadID]
		if cm.ThreadID != "" {
			seenThread[cm.ThreadID] = true
		}
		borderStyle := StyleInfo
		if cm.Draft {
			borderStyle = StyleAccent
		} else if cm.Resolved {
			borderStyle = StyleDim
		}

		if isReply {
			innerW := max(12, cardW-6)
			hdr := TruncateText(fmt.Sprintf("↳ @%s: %s", cm.Author, cBody), innerW)
			rows = append(rows,
				diffVisualRow{patchIdx: patchIdx, rendered: indent + borderStyle.Render("│ ╭"+strings.Repeat("─", innerW+2)+"╮")},
				diffVisualRow{patchIdx: patchIdx, rendered: indent + borderStyle.Render("╰─│ ") + StyleText.Render(PadRight(hdr, innerW)) + borderStyle.Render(" │")},
			)
			if rLine := formatReactionsLine(cm.Reactions); rLine != "" {
				rows = append(rows, diffVisualRow{
					patchIdx: patchIdx,
					rendered: indent + borderStyle.Render("  │ ") + PadRight(rLine, innerW) + borderStyle.Render(" │"),
				})
			}
			rows = append(rows, diffVisualRow{patchIdx: patchIdx, rendered: indent + borderStyle.Render("  ╰"+strings.Repeat("─", innerW+2)+"╯")})
			continue
		}

		innerW := max(14, cardW-4)
		lineTag := fmt.Sprintf("L%d", cm.Line)
		if cm.StartLine > 0 && cm.StartLine != cm.Line {
			lineTag = fmt.Sprintf("L%d-%d", cm.StartLine, cm.Line)
		}
		hdrText := fmt.Sprintf("💬 @%s · %s", cm.Author, lineTag)
		if cm.Draft {
			hdrText = fmt.Sprintf("✎ [pending %s] @%s", lineTag, cm.Author)
		} else if cm.Resolved {
			hdrText = fmt.Sprintf("✓ [resolved] @%s · %s", cm.Author, lineTag)
		}
		rows = append(rows,
			diffVisualRow{patchIdx: patchIdx, rendered: indent + borderStyle.Render("╭"+strings.Repeat("─", innerW+2)+"╮")},
			diffVisualRow{patchIdx: patchIdx, rendered: indent + borderStyle.Render("│ ") + borderStyle.Bold(true).Render(PadRight(TruncateText(hdrText, innerW), innerW)) + borderStyle.Render(" │")},
		)
		for _, seg := range wrapPlain(cBody, innerW) {
			rows = append(rows, diffVisualRow{
				patchIdx: patchIdx,
				rendered: indent + borderStyle.Render("│ ") + StyleText.Render(PadRight(seg, innerW)) + borderStyle.Render(" │"),
			})
		}
		if rLine := formatReactionsLine(cm.Reactions); rLine != "" {
			rows = append(rows, diffVisualRow{
				patchIdx: patchIdx,
				rendered: indent + borderStyle.Render("│ ") + PadRight(rLine, innerW) + borderStyle.Render(" │"),
			})
		}
		rows = append(rows, diffVisualRow{patchIdx: patchIdx, rendered: indent + borderStyle.Render("╰"+strings.Repeat("─", innerW+2)+"╯")})
	}
	return rows
}

func (m *Model) renderInlineComposeRows(patchIdx, gutterW, textW int) []diffVisualRow {
	indent := strings.Repeat(" ", gutterW)
	cardW := clampInt(textW, 28, 84)
	innerW := max(16, cardW-4)

	loc := fmt.Sprintf("comment L%d (%s)", m.inlineTarget.Line, m.inlineTarget.Side)
	if m.inlineTarget.StartLine > 0 && m.inlineTarget.StartLine != m.inlineTarget.Line {
		loc = fmt.Sprintf("comment L%d–L%d (%s)", m.inlineTarget.StartLine, m.inlineTarget.Line, m.inlineTarget.Side)
	}
	if m.inlineReplyThread != nil {
		loc = "reply to thread · " + loc
	}

	modeLbl := "Post now"
	switch m.inlineMode {
	case InlineModeDraft:
		modeLbl = "Pending review ([A])"
	case InlineModeReply:
		modeLbl = "Reply"
	}
	hdr := TruncateText(fmt.Sprintf("✎ %s · [%s]", loc, modeLbl), innerW)
	prompt := m.inlineCommentBody + StyleAccentBd.Render("█")
	if m.inlineCommentBody == "" {
		prompt = StyleDim.Render("type your comment…")
	}
	footer := TruncateText("Enter submit · Tab mode · Ctrl+E editor · Esc cancel", innerW)

	return []diffVisualRow{
		{patchIdx: patchIdx, rendered: indent + StyleAccent.Render("╭"+strings.Repeat("─", innerW+2)+"╮")},
		{patchIdx: patchIdx, rendered: indent + StyleAccent.Render("│ ") + StyleAccentBd.Render(PadRight(hdr, innerW)) + StyleAccent.Render(" │")},
		{patchIdx: patchIdx, rendered: indent + StyleAccent.Render("│ ") + PadRight(TruncateText("> "+prompt, innerW), innerW) + StyleAccent.Render(" │")},
		{patchIdx: patchIdx, rendered: indent + StyleAccent.Render("│ ") + StyleDim.Render(PadRight(footer, innerW)) + StyleAccent.Render(" │")},
		{patchIdx: patchIdx, rendered: indent + StyleAccent.Render("╰"+strings.Repeat("─", innerW+2)+"╯")},
	}
}
