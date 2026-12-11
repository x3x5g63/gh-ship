package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func (m *Model) prIcon(p github.PRPipeline) string {
	switch {
	case p.WaitingPostMerge:
		return StatusIcon("running", m.spinner)
	case p.HasPostMerge && github.IsActive(p.PostMerge.State):
		if p.PostMerge.Failing {
			return StatusIcon("failure", m.spinner)
		}
		return StatusIcon("running", m.spinner)
	case p.HasChecks && github.IsActive(p.Checks.State):
		if p.Checks.Failing {
			return StatusIcon("failure", m.spinner)
		}
		return StatusIcon("running", m.spinner)
	case p.HasPostMerge && p.PostMerge.State == "failure":
		return StatusIcon("failure", m.spinner)
	case p.HasChecks && p.Checks.State == "failure":
		return StatusIcon("failure", m.spinner)
	case p.PR.Merged:
		return StatusIcon("success", m.spinner)
	case p.PR.State == "closed":
		return StatusIcon("skipped", m.spinner)
	case p.PR.Draft:
		return StyleDim.Render("○")
	default:
		if p.HasChecks && p.Checks.State == "success" {
			return StatusIcon("success", m.spinner)
		}
		return StyleAccent.Render("●")
	}
}

func (m *Model) stageSummaryBadge(has bool, b github.Build, waiting bool, notMerged bool) string {
	if waiting {
		return StatusIcon("running", m.spinner) + " " + StyleAccent.Render("waiting")
	}
	if notMerged {
		return StyleDim.Render("○ pending")
	}
	if !has {
		return StyleDim.Render("– none")
	}
	iconState := b.State
	if b.Failing {
		iconState = "failure"
	}
	if github.IsActive(b.State) {
		return StatusIcon(iconState, m.spinner) + " " + StyleAccent.Render("running")
	}
	return StatusIcon(iconState, m.spinner) + " " + StyleDim.Render(FormatDuration(float64(b.Seconds)))
}

func (m *Model) renderPRsPanel(rect Rect, hits *[]Hitbox) string {
	c := m.ctrl
	var noteParts []string
	if c.PROpenOnly {
		noteParts = append(noteParts, "open")
	}
	if c.PRMineOnly {
		if c.CurrentUser != "" {
			noteParts = append(noteParts, "@"+c.CurrentUser)
		} else {
			noteParts = append(noteParts, "mine")
		}
	}
	if c.PRRunningOnly {
		noteParts = append(noteParts, "active")
	}
	note := strings.Join(noteParts, " · ")
	corner := ""
	if len(c.PRPipelines) > 0 {
		corner = fmt.Sprintf("%d/%d", c.SelectedPRIndex()+1, len(c.PRPipelines))
	}

	innerW := max(10, rect.W-2)
	innerH := max(1, rect.H-2)
	now := time.Now()

	if len(c.PRPipelines) == 0 && !c.LastUpdated.IsZero() {
		msg := "no pull requests match this filter"
		if c.PRRunningOnly && c.PRActiveCount() == 0 {
			msg = "no pull requests active right now"
		}
		padTop := strings.Repeat("\n", max(0, innerH/2-1))
		body := padTop + PadRight("  "+StyleDim.Render(TruncateText(msg, innerW-4)), innerW)
		return RenderPanel("prs", note, corner, ColorDim, rect.W, rect.H, m.focusPanel == "builds", nil, body)
	}

	rowHeights := make([]int, len(c.PRPipelines))
	totalRowsHeight := 0
	selStartY := 0
	selEndY := 0
	for i, p := range c.PRPipelines {
		active := p.WaitingPostMerge ||
			(p.HasChecks && github.IsActive(p.Checks.State)) ||
			(p.HasPostMerge && github.IsActive(p.PostMerge.State))
		h := 2
		if active {
			h = 3
		}
		rowHeights[i] = h
		if p.PR.Number == c.SelectedPR {
			selStartY = totalRowsHeight
			selEndY = totalRowsHeight + h
		}
		totalRowsHeight += h
	}

	if selStartY < m.buildsScroll {
		m.buildsScroll = selStartY
	} else if selEndY > m.buildsScroll+innerH {
		m.buildsScroll = selEndY - innerH
	}
	m.buildsScroll = clampInt(m.buildsScroll, 0, max(0, totalRowsHeight-innerH))

	var allLines []string
	for i, p := range c.PRPipelines {
		current := p.PR.Number == c.SelectedPR
		checksActive := p.HasChecks && github.IsActive(p.Checks.State)
		postActive := p.HasPostMerge && github.IsActive(p.PostMerge.State)
		active := p.WaitingPostMerge || checksActive || postActive

		marker := " "
		if current {
			marker = StyleAccentBd.Render("▎")
		}
		icon := m.prIcon(p)
		numStr := fmt.Sprintf("#%d", p.PR.Number)
		agoStr := FormatAgo(p.PR.UpdatedAt, now)

		titleMax := max(4, innerW-len(numStr)-lipgloss.Width(agoStr)-6)
		titleStr := TruncateText(p.PR.Title, titleMax)
		numStyle := StyleDim
		titleStyle := StyleDim
		if p.PR.State == "open" || p.PR.Merged || current {
			titleStyle = StyleText
			numStyle = StyleAccent
		}
		if current {
			titleStyle = StyleBold
			numStyle = StyleAccentBd
		}
		left1 := marker + icon + " " + numStyle.Render(numStr) + " " + titleStyle.Render(titleStr)
		gap1 := max(1, innerW-lipgloss.Width(left1)-lipgloss.Width(agoStr))
		line1 := left1 + strings.Repeat(" ", gap1) + StyleDim.Render(agoStr)

		// Stage mini badges on right of line 2.
		cBadge := StyleDim.Render("–")
		if p.HasChecks {
			st := p.Checks.State
			if p.Checks.Failing {
				st = "failure"
			}
			cBadge = StatusIcon(st, m.spinner)
		}
		pBadge := StyleDim.Render("–")
		if p.WaitingPostMerge {
			pBadge = StatusIcon("running", m.spinner)
		} else if p.HasPostMerge {
			st := p.PostMerge.State
			if p.PostMerge.Failing {
				st = "failure"
			}
			pBadge = StatusIcon(st, m.spinner)
		}
		metaBadges := ""
		if p.PR.Mergeable == "CONFLICTING" {
			metaBadges += StyleBadBd.Render("⚡") + " "
		} else if p.PR.State == "open" && !p.PR.Merged && p.PR.IsBehind() {
			metaBadges += StyleWarn.Render("⇣") + " "
		}
		switch p.PR.ReviewDecision {
		case "APPROVED":
			metaBadges += StyleOK.Render("✓r") + " "
		case "CHANGES_REQUESTED":
			metaBadges += StyleBad.Render("!r") + " "
		}
		stageMini := metaBadges + cBadge + StyleDim.Render("→") + pBadge
		if p.PR.Merged {
			stageMini = metaBadges + cBadge + StyleInfo.Render("→") + pBadge
		}

		branchLabel := p.PR.HeadRef + "→" + p.PR.BaseRef
		branchStyle := StyleInfo
		if p.PR.Merged {
			branchStyle = StyleAccent
		} else if p.PR.State == "closed" {
			branchStyle = StyleDim
		}
		authorSuffix := ""
		if p.PR.Author != "" {
			authorSuffix = " · " + p.PR.Author
		}
		availBranch := max(4, innerW-lipgloss.Width(stageMini)-lipgloss.Width(authorSuffix)-5)
		branchTrunc := TruncateText(branchLabel, availBranch)
		left2 := marker + "  " + branchStyle.Render(branchTrunc) + StyleDim.Render(authorSuffix)
		gap2 := max(1, innerW-lipgloss.Width(left2)-lipgloss.Width(stageMini))
		line2 := left2 + strings.Repeat(" ", gap2) + stageMini

		rowStartLine := len(allLines)
		allLines = append(allLines, line1, line2)

		if active {
			var activeBuild github.Build
			hasBuild := false
			if postActive {
				activeBuild = p.PostMerge
				hasBuild = true
			} else if checksActive {
				activeBuild = p.Checks
				hasBuild = true
			}
			barCells := max(4, innerW-4)
			var bar string
			if !hasBuild {
				bar = RenderEtaBar(barCells, true, 0, 0, 0, 0, ColorAccent, m.spinner)
			} else {
				elapsed := max(0.0, float64(now.UnixMilli()-github.Ms(activeBuild.StartedAt))/1000.0)
				total := activeBuild.Usual
				if current && c.Estimate.Known {
					total = c.Estimate.Total
				}
				fill := ColorAccent
				if activeBuild.Failing {
					fill = ColorBad
				}
				bar = RenderEtaBar(barCells, true, elapsed, total, 0, 0, fill, m.spinner)
			}
			allLines = append(allLines, marker+"  "+bar)
		}

		for l := rowStartLine; l < rowStartLine+rowHeights[i]; l++ {
			visY := l - m.buildsScroll
			if visY >= 0 && visY < innerH {
				*hits = append(*hits, Hitbox{
					Rect:   Rect{X: rect.X + 1, Y: rect.Y + 1 + visY, W: innerW, H: 1},
					Action: HitSelectPR,
					IntVal: int64(p.PR.Number),
				})
			}
		}
	}

	endLine := min(len(allLines), m.buildsScroll+innerH)
	visible := strings.Join(allLines[m.buildsScroll:endLine], "\n")
	return RenderPanel("prs", note, corner, ColorDim, rect.W, rect.H, m.focusPanel == "builds", nil, visible)
}

func (m *Model) renderPRSummaryPanel(rect Rect, hits *[]Hitbox) string {
	c := m.ctrl
	p, ok := c.SelectedPRPipeline()
	if !ok {
		return RenderPanel("pr", "", "", ColorDim, rect.W, rect.H, false, nil, "")
	}

	lifecycle := p.PR.LifecycleState()
	noteParts := []string{
		fmt.Sprintf("#%d", p.PR.Number),
		fmt.Sprintf("%s → %s", p.PR.HeadRef, p.PR.BaseRef),
		p.PR.Author,
	}
	if p.PR.ChangedFiles > 0 {
		noteParts = append(noteParts, fmt.Sprintf("+%d -%d (%d files)", p.PR.Additions, p.PR.Deletions, p.PR.ChangedFiles))
	}
	if p.PR.Mergeable == "CONFLICTING" {
		noteParts = append(noteParts, "⚡ conflict")
	} else if p.PR.State == "open" && !p.PR.Merged && p.PR.IsBehind() {
		noteParts = append(noteParts, "⇣ behind "+p.PR.BaseRef)
	}
	switch p.PR.ReviewDecision {
	case "APPROVED":
		noteParts = append(noteParts, "✓ approved")
	case "CHANGES_REQUESTED":
		noteParts = append(noteParts, "! changes requested")
	}
	note := strings.Join(noteParts, " · ")
	corner := lifecycle
	cornerColor := ColorAccent
	switch {
	case p.PR.Mergeable == "CONFLICTING":
		corner = "conflict"
		cornerColor = ColorBad
	case p.HasPostMerge && p.PostMerge.State == "failure", p.HasChecks && p.Checks.State == "failure":
		cornerColor = ColorBad
	case p.PR.Merged && (!p.HasPostMerge || p.PostMerge.State == "success"):
		cornerColor = ColorOK
	case lifecycle == "closed" || lifecycle == "draft":
		cornerColor = ColorDim
	}

	innerW := max(20, rect.W-2)
	build, hasBuild := c.SelectedBuild()

	var headline, basis string
	var headColor lipgloss.TerminalColor = ColorDim
	if hasBuild {
		headline, basis, headColor = m.headlineAndBasis()
	} else if c.PRStage == github.StagePostMerge {
		switch {
		case !p.PR.Merged:
			headline = "Awaiting merge"
		case p.WaitingPostMerge:
			headline = "Waiting for post-merge…"
			headColor = ColorAccent
		default:
			headline = "No post-merge runs"
		}
	} else {
		headline = "No checks yet"
	}

	// Row 1: PR Title + Headline
	headStyled := lipgloss.NewStyle().Foreground(headColor).Bold(true).Render(headline)
	headW := lipgloss.Width(headStyled)
	titleMax := max(8, innerW-headW-8)
	titleStr := m.prIcon(p) + " " + StyleAccentBd.Render(fmt.Sprintf("#%d", p.PR.Number)) + " " + StyleBold.Render(TruncateText(p.PR.Title, titleMax))
	gap1 := max(1, innerW-lipgloss.Width(titleStr)-headW)
	row1 := titleStr + strings.Repeat(" ", gap1) + headStyled

	// Row 2: Two-stage clickable switcher bar
	checksSel := c.PRStage == github.StageChecks
	postSel := c.PRStage == github.StagePostMerge

	formatPill := func(name string, summary string, selected bool) string {
		prefix := "  "
		nameStyled := StyleDim.Render(name)
		if selected {
			prefix = StyleAccentBd.Render("▸ ")
			nameStyled = StyleBold.Render(name)
		}
		return prefix + nameStyled + " " + summary
	}

	cSummary := m.stageSummaryBadge(p.HasChecks, p.Checks, false, false)
	pSummary := m.stageSummaryBadge(p.HasPostMerge, p.PostMerge, p.WaitingPostMerge, !p.PR.Merged)
	cPill := formatPill("PR Checks", cSummary, checksSel)
	pPill := formatPill("Post-Merge", pSummary, postSel)
	arrow := StyleDim.Render("  →  ")

	type prActionBtn struct {
		text   string
		action HitAction
	}
	var rightBtns []prActionBtn
	rightBtns = append(rightBtns, prActionBtn{RenderKeycap("t", "stage", false), HitTogglePRStage})
	diffLbl := "diff"
	if p.PR.ChangedFiles > 0 {
		diffLbl = fmt.Sprintf("diff(%d)", p.PR.ChangedFiles)
	}
	rightBtns = append(rightBtns, prActionBtn{RenderToggle("d", diffLbl, m.prDiffOpen, true), HitTogglePRDiff})
	if p.PR.State == "open" && !p.PR.Merged {
		if p.PR.Mergeable == "CONFLICTING" {
			rightBtns = append(rightBtns, prActionBtn{RenderKeycap("X", "resolve", false), HitOpenConflictModal})
		} else if p.PR.IsBehind() {
			rightBtns = append(rightBtns, prActionBtn{RenderKeycap("U", "update", false), HitOpenUpdateBranchModal})
		}
		rightBtns = append(rightBtns,
			prActionBtn{RenderKeycap("A", "review", false), HitOpenReviewModal},
			prActionBtn{RenderKeycap("M", "merge", p.PR.Mergeable != "CONFLICTING"), HitOpenMergeModal},
		)
	}

	stageY := rect.Y + 2
	cx := rect.X + 1
	cw := lipgloss.Width(cPill)
	px := cx + cw + lipgloss.Width(arrow)
	pw := lipgloss.Width(pPill)
	*hits = append(*hits,
		Hitbox{Rect: Rect{X: cx, Y: stageY, W: cw, H: 1}, Action: HitSelectPRStage, StrVal: github.StageChecks},
		Hitbox{Rect: Rect{X: px, Y: stageY, W: pw, H: 1}, Action: HitSelectPRStage, StrVal: github.StagePostMerge},
	)

	leftRow2 := cPill + arrow + pPill
	if scope, ok := c.CurrentRerunScope(); ok && scope.CanRerunFailed() {
		rerunBtn := prActionBtn{RenderKeycap("R", "rerun", false), HitOpenRerunModal}
		extraW := lipgloss.Width(rerunBtn.text) + 1
		curW := 0
		for i, b := range rightBtns {
			if i > 0 {
				curW++
			}
			curW += lipgloss.Width(b.text)
		}
		if lipgloss.Width(leftRow2)+curW+extraW+2 <= innerW {
			rightBtns = append(rightBtns, rerunBtn)
		}
	}
	var btnsStr string
	btnsW := 0
	for i, b := range rightBtns {
		w := lipgloss.Width(b.text)
		if i > 0 {
			btnsW++
		}
		btnsW += w
	}
	if lipgloss.Width(leftRow2)+btnsW+2 <= innerW {
		gap2 := innerW - lipgloss.Width(leftRow2) - btnsW
		bx := rect.X + 1 + lipgloss.Width(leftRow2) + gap2
		var sb strings.Builder
		for i, b := range rightBtns {
			if i > 0 {
				sb.WriteByte(' ')
				bx++
			}
			w := lipgloss.Width(b.text)
			*hits = append(*hits, Hitbox{Rect: Rect{X: bx, Y: stageY, W: w, H: 1}, Action: b.action})
			sb.WriteString(b.text)
			bx += w
		}
		btnsStr = strings.Repeat(" ", gap2) + sb.String()
	}
	row2 := leftRow2 + btnsStr

	lines := []string{row1, row2}
	if hasBuild {
		lines = append(lines, m.renderBuildMetricsRows(rect, build, basis, len(lines), true, hits)...)
	} else {
		var msg string
		shortMerge := p.PR.MergeCommitSHA
		if len(shortMerge) > 7 {
			shortMerge = shortMerge[:7]
		}
		shortHead := p.PR.HeadSHA
		if len(shortHead) > 7 {
			shortHead = shortHead[:7]
		}
		if c.PRStage == github.StagePostMerge {
			switch {
			case !p.PR.Merged:
				msg = fmt.Sprintf("PR #%d is still %s — merge it to track post-merge pipelines on %s.", p.PR.Number, lifecycle, p.PR.BaseRef)
			case p.WaitingPostMerge:
				msg = fmt.Sprintf("Waiting for GitHub to dispatch post-merge workflows on %s (%s)…", p.PR.BaseRef, shortMerge)
			default:
				msg = fmt.Sprintf("No post-merge workflows were triggered on %s (%s).", p.PR.BaseRef, shortMerge)
			}
		} else {
			msg = fmt.Sprintf("No GitHub Actions runs found for head commit %s.", shortHead)
		}
		lines = append(lines, "  "+StyleDim.Render(TruncateText(msg, innerW-2)))
		if p.PR.Merged && p.PR.MergedAt != "" {
			lines = append(lines, "  "+StyleDim.Render("merged "+FormatAgo(p.PR.MergedAt, time.Now())+" into "+p.PR.BaseRef+" · [o] open PR on github"))
		}
	}

	_ = math.Abs
	return RenderPanel("pr", note, corner, cornerColor, rect.W, rect.H, false, nil, strings.Join(lines, "\n"))
}
