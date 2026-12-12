package tui

import (
	"fmt"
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

	const rowHeight = 2
	totalRowsHeight := len(c.PRPipelines) * rowHeight
	selStartY := 0
	selEndY := 0
	if idx := c.SelectedPRIndex(); idx >= 0 {
		selStartY = idx * rowHeight
		selEndY = selStartY + rowHeight
	}

	if selStartY < m.buildsScroll {
		m.buildsScroll = selStartY
	} else if selEndY > m.buildsScroll+innerH {
		m.buildsScroll = selEndY - innerH
	}
	m.buildsScroll = clampInt(m.buildsScroll, 0, max(0, totalRowsHeight-innerH))

	var allLines []string
	for _, p := range c.PRPipelines {
		current := p.PR.Number == c.SelectedPR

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
		availBranch := innerW - lipgloss.Width(stageMini) - lipgloss.Width(authorSuffix) - 5
		if availBranch < 8 && authorSuffix != "" {
			authorSuffix = ""
			availBranch = innerW - lipgloss.Width(stageMini) - 5
		}
		availBranch = max(4, availBranch)
		branchTrunc := TruncateText(branchLabel, availBranch)
		left2 := marker + "  " + branchStyle.Render(branchTrunc) + StyleDim.Render(authorSuffix)
		gap2 := max(1, innerW-lipgloss.Width(left2)-lipgloss.Width(stageMini))
		line2 := left2 + strings.Repeat(" ", gap2) + stageMini

		rowStartLine := len(allLines)
		allLines = append(allLines, line1, line2)

		for l := rowStartLine; l < rowStartLine+rowHeight; l++ {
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

	// Row 1: PR Title + concise lifecycle / readiness headline.
	headline := lifecycle
	var headColor lipgloss.TerminalColor = ColorDim
	switch {
	case p.PR.Mergeable == "CONFLICTING":
		headline = "⚡ merge conflict"
		headColor = ColorBad
	case p.WaitingPostMerge:
		headline = "Waiting for post-merge…"
		headColor = ColorAccent
	case p.HasPostMerge && github.IsActive(p.PostMerge.State):
		headline = "Post-merge running"
		headColor = ColorAccent
		if p.PostMerge.Failing {
			headline = "Post-merge failing"
			headColor = ColorBad
		}
	case p.HasPostMerge && p.PostMerge.State == "failure":
		headline = "Post-merge failed"
		headColor = ColorBad
	case p.PR.Merged:
		headline = "Merged"
		headColor = ColorOK
	case p.PR.State == "closed":
		headline = "Closed"
		headColor = ColorDim
	case p.HasChecks && github.IsActive(p.Checks.State):
		headline = "Checks running"
		headColor = ColorAccent
		if p.Checks.Failing {
			headline = "Checks failing"
			headColor = ColorBad
		}
	case p.HasChecks && p.Checks.State == "failure":
		headline = "Checks failed"
		headColor = ColorBad
	case p.PR.ReviewDecision == "CHANGES_REQUESTED":
		headline = "Changes requested"
		headColor = ColorBad
	case p.PR.IsBehind():
		headline = "Behind " + p.PR.BaseRef
		headColor = ColorWarn
	case p.HasChecks && p.Checks.State == "success" && p.PR.ReviewDecision == "APPROVED":
		headline = "Ready to merge"
		headColor = ColorOK
	case p.HasChecks && p.Checks.State == "success":
		headline = "Checks passed"
		headColor = ColorOK
	case p.PR.Draft:
		headline = "Draft"
		headColor = ColorDim
	}

	headStyled := lipgloss.NewStyle().Foreground(headColor).Bold(true).Render(headline)
	headW := lipgloss.Width(headStyled)
	titleMax := max(8, innerW-headW-8)
	titleStr := m.prIcon(p) + " " + StyleAccentBd.Render(fmt.Sprintf("#%d", p.PR.Number)) + " " + StyleBold.Render(TruncateText(p.PR.Title, titleMax))
	gap1 := max(1, innerW-lipgloss.Width(titleStr)-headW)
	row1 := titleStr + strings.Repeat(" ", gap1) + headStyled

	// Row 2: Two-stage clickable switcher bar + stage/runs navigation buttons.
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
	arrow := StyleDim.Render(" → ")

	stageY := rect.Y + 2
	cx := rect.X + 1
	cw := lipgloss.Width(cPill)
	px := cx + cw + lipgloss.Width(arrow)
	pw := lipgloss.Width(pPill)
	*hits = append(*hits,
		Hitbox{Rect: Rect{X: cx, Y: stageY, W: cw, H: 1}, Action: HitSelectPRStage, StrVal: github.StageChecks},
		Hitbox{Rect: Rect{X: px, Y: stageY, W: pw, H: 1}, Action: HitSelectPRStage, StrVal: github.StagePostMerge},
	)

	type prActionBtn struct {
		text   string
		action HitAction
	}
	renderBtnRow := func(left string, y int, btns []prActionBtn) string {
		var selected []prActionBtn
		btnsW := 0
		for _, b := range btns {
			w := lipgloss.Width(b.text)
			extra := w
			if len(selected) > 0 {
				extra++
			}
			if lipgloss.Width(left)+btnsW+extra+2 > innerW {
				continue
			}
			selected = append(selected, b)
			btnsW += extra
		}
		if len(selected) == 0 {
			return left
		}
		gap := max(1, innerW-lipgloss.Width(left)-btnsW)
		bx := rect.X + 1 + lipgloss.Width(left) + gap
		var sb strings.Builder
		for i, b := range selected {
			if i > 0 {
				sb.WriteByte(' ')
				bx++
			}
			w := lipgloss.Width(b.text)
			*hits = append(*hits, Hitbox{Rect: Rect{X: bx, Y: y, W: w, H: 1}, Action: b.action})
			sb.WriteString(b.text)
			bx += w
		}
		return left + strings.Repeat(" ", gap) + sb.String()
	}

	leftRow2 := cPill + arrow + pPill
	row2Btns := []prActionBtn{
		{RenderKeycap("t", "stage", false), HitTogglePRStage},
		{RenderKeycap("v", "runs", true), HitToggleView},
	}
	if scope, ok := c.CurrentRerunScope(); ok && scope.CanRerunFailed() {
		row2Btns = append(row2Btns, prActionBtn{RenderKeycap("R", "rerun", false), HitOpenRerunModal})
	}
	row2 := renderBtnRow(leftRow2, stageY, row2Btns)

	// Row 3: Active stage status detail + PR workflow actions.
	build, hasBuild := c.SelectedBuild()
	var detail string
	if hasBuild {
		wfNoun := "workflow"
		if len(build.Runs) != 1 {
			wfNoun = "workflows"
		}
		detail = fmt.Sprintf("%d %s on %s (%s) · %s", len(build.Runs), wfNoun, build.Branch, build.SHA, build.State)
		if len(build.Workflows) > 0 {
			detail = fmt.Sprintf("%s (%s) · %s", strings.Join(build.Workflows, ", "), build.SHA, build.State)
		}
	} else {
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
				detail = fmt.Sprintf("PR #%d is %s — merge to track post-merge on %s", p.PR.Number, lifecycle, p.PR.BaseRef)
			case p.WaitingPostMerge:
				detail = fmt.Sprintf("waiting for post-merge workflows on %s (%s)…", p.PR.BaseRef, shortMerge)
			default:
				detail = fmt.Sprintf("no post-merge workflows on %s (%s)", p.PR.BaseRef, shortMerge)
			}
		} else {
			detail = fmt.Sprintf("no actions runs found for head %s", shortHead)
		}
		if p.PR.Merged && p.PR.MergedAt != "" && !p.WaitingPostMerge {
			detail = "merged " + FormatAgo(p.PR.MergedAt, time.Now()) + " into " + p.PR.BaseRef
		}
	}

	var row3Btns []prActionBtn
	if p.PR.State == "open" && !p.PR.Merged {
		reviewLbl := "review"
		if drafts := m.draftComments[p.PR.Number]; len(drafts) > 0 {
			reviewLbl = fmt.Sprintf("review(%d)", len(drafts))
		}
		if p.PR.Mergeable == "CONFLICTING" {
			row3Btns = append(row3Btns, prActionBtn{RenderKeycap("X", "resolve", false), HitOpenConflictModal})
		} else if p.PR.IsBehind() {
			row3Btns = append(row3Btns, prActionBtn{RenderKeycap("U", "update", false), HitOpenUpdateBranchModal})
		}
		row3Btns = append(row3Btns,
			prActionBtn{RenderKeycap("A", reviewLbl, false), HitOpenReviewModal},
			prActionBtn{RenderKeycap("M", "merge", p.PR.Mergeable != "CONFLICTING"), HitOpenMergeModal},
		)
	}

	btnsTotalW := 0
	for i, b := range row3Btns {
		if i > 0 {
			btnsTotalW++
		}
		btnsTotalW += lipgloss.Width(b.text)
	}
	detailMax := max(8, innerW-btnsTotalW-4)
	leftRow3 := "  " + StyleDim.Render(TruncateText(detail, detailMax))
	row3 := renderBtnRow(leftRow3, rect.Y+3, row3Btns)

	lines := []string{row1, row2, row3}
	return RenderPanel("pr", note, corner, cornerColor, rect.W, rect.H, false, nil, strings.Join(lines, "\n"))
}
