package tui

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// Rect represents a screen region for mouse hit testing.
type Rect struct {
	X, Y, W, H int
}

// Contains reports whether (x, y) falls inside r.
func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// HitAction identifies an action triggered by clicking a registered hitbox.
type HitAction int

const (
	HitNone HitAction = iota
	HitRepoMenu
	HitToggleMain
	HitToggleBranch
	HitToggleRunning
	HitToggleSkipped
	HitRefresh
	HitHelp
	HitSelectBuild
	HitSelectJob
	HitSelectStep
	HitSelectFailure
	HitPrevious
	HitCameFrom
	HitCopyLink
	HitCopyFailure
	HitOpenGitHub
	HitToggleWrap
	HitToggleTall
	HitToggleDiffSplit
	HitFollowEnd
	HitFocusPanel
	HitDismissModal
	HitToggleView
	HitSelectPR
	HitSelectPRStage
	HitTogglePRStage
	HitTogglePROpen
	HitTogglePRMine
	HitTogglePRRunning
	HitSelectDiffFile
	HitSelectDiffLine
	HitOpenInlineComment
	HitToggleDiffRange
	HitOpenReviewModal
	HitOpenMergeModal
	HitOpenUpdateBranchModal
	HitOpenConflictModal
	HitOpenRerunModal
	HitToggleResolveThread
	HitSelectPRTab
	HitSelectPRCommit
	HitOpenConvComment
	HitOpenDraftModal
	HitToggleFileViewed
)

// Hitbox maps a screen rectangle to an action and optional payload.
type Hitbox struct {
	Rect   Rect
	Action HitAction
	StrVal string
	IntVal int64
}

// LayoutRegions stores panel bounds for wheel scrolling and compact navigation.
type LayoutRegions struct {
	Wide          bool
	BuildsRect    Rect
	BuildRect     Rect
	JobsRect      Rect
	StepsRect     Rect
	LogRect       Rect
	LogBodyRect   Rect
	ConvRect      Rect
	CommitsRect   Rect
	DiffFilesRect Rect
	DiffBodyRect  Rect
}

// LogDisplayRow represents one rendered line inside the log viewport.
type LogDisplayRow struct {
	LineIdx     int
	Heading     string
	Pending     bool
	IsNote      bool
	Rendered    string
	Highlighted bool
}

func (m *Model) renderTopBar(width int, hits *[]Hitbox) string {
	c := m.ctrl
	repoLbl := c.Repo
	if repoLbl == "" {
		repoLbl = "pick a repository"
	}
	mainLbl := c.BaseBranch()
	if mainLbl == "" {
		mainLbl = "main"
	}
	branchLbl := "current branch"
	if c.BranchFilter != "" && !c.MainOnly() {
		branchLbl = c.BranchFilter
	}
	_, hasBuild := c.SelectedBuild()
	branchActive := c.BranchFilter != "" || hasBuild

	runLbl := "running"
	if ac := c.ActiveCount(); ac > 0 {
		runLbl = fmt.Sprintf("%d running", ac)
	}

	updLbl := "loading…"
	if !c.LastUpdated.IsZero() {
		s := max(0, int(time.Since(c.LastUpdated).Seconds()))
		if s < 2 {
			updLbl = "updated just now"
		} else {
			updLbl = fmt.Sprintf("updated %ds ago", s)
		}
	}

	type segment struct {
		text   string
		action HitAction
	}
	viewLabel := "prs"
	if c.View == app.ViewRuns {
		viewLabel = "runs"
	}

	leftSegs := []segment{
		{StyleAccentBd.Render("gh-ship"), HitNone},
		{RenderKeycap("g", repoLbl, true), HitRepoMenu},
		{RenderKeycap("v", viewLabel, true), HitToggleView},
		{StyleDim.Render("filter"), HitNone},
	}
	if c.View == app.ViewPRs {
		mineLbl := "mine"
		if c.CurrentUser != "" {
			mineLbl = "@" + c.CurrentUser
		}
		prRunLbl := "active"
		if ac := c.PRActiveCount(); ac > 0 {
			prRunLbl = fmt.Sprintf("%d active", ac)
		}
		leftSegs = append(leftSegs,
			segment{RenderToggle("m", "open", c.PROpenOnly, true), HitTogglePROpen},
			segment{RenderToggle("f", mineLbl, c.PRMineOnly, true), HitTogglePRMine},
			segment{RenderToggle("a", prRunLbl, c.PRRunningOnly, c.PRActiveCount() > 0 || c.PRRunningOnly), HitTogglePRRunning},
		)
	} else {
		leftSegs = append(leftSegs,
			segment{RenderToggle("m", mainLbl, c.MainOnly(), true), HitToggleMain},
			segment{RenderToggle("f", branchLbl, c.BranchFilter != "" && !c.MainOnly(), branchActive), HitToggleBranch},
			segment{RenderToggle("a", runLbl, c.RunningOnly, c.ActiveCount() > 0 || c.RunningOnly), HitToggleRunning},
			segment{RenderToggle("s", "skipped", c.ShowSkipped, true), HitToggleSkipped},
		)
	}

	var rightSegs []segment
	if c.Busy() {
		rightSegs = append(rightSegs, segment{StatusIcon("running", m.spinner), HitNone})
	}
	rightSegs = append(rightSegs,
		segment{RenderKeycap("r", updLbl, false), HitRefresh},
		segment{RenderKeycap("?", "keys", false), HitHelp},
	)

	var leftBuf strings.Builder
	x := 1
	leftBuf.WriteByte(' ')
	for i, seg := range leftSegs {
		w := lipgloss.Width(seg.text)
		if x+w > width-24 && i > 1 {
			break
		}
		if seg.action != HitNone {
			*hits = append(*hits, Hitbox{Rect: Rect{X: x, Y: 0, W: w, H: 1}, Action: seg.action})
		}
		leftBuf.WriteString(seg.text)
		leftBuf.WriteByte(' ')
		x += w + 1
	}

	var rightBuf strings.Builder
	rightW := 0
	for i, seg := range rightSegs {
		w := lipgloss.Width(seg.text)
		if i > 0 {
			rightW++
		}
		rightW += w
	}
	rx := max(x, width-rightW-1)
	curX := rx
	for i, seg := range rightSegs {
		if i > 0 {
			rightBuf.WriteByte(' ')
			curX++
		}
		w := lipgloss.Width(seg.text)
		if seg.action != HitNone {
			*hits = append(*hits, Hitbox{Rect: Rect{X: curX, Y: 0, W: w, H: 1}, Action: seg.action})
		}
		rightBuf.WriteString(seg.text)
		curX += w
	}

	gap := max(1, rx-x)
	return leftBuf.String() + strings.Repeat(" ", gap) + rightBuf.String()
}

func (m *Model) renderCompactTabs(width int, hits *[]Hitbox) string {
	type tabItem struct {
		key, name, panel string
		prTab            PRTab
		active           bool
	}
	var tabs []tabItem
	if m.ctrl.View == app.ViewPRs {
		tabs = []tabItem{
			{"1", "prs", "builds", "", m.focusPanel == "builds"},
			{"2", "conv", "log", PRTabConversation, m.focusPanel != "builds" && m.prTab == PRTabConversation},
			{"3", "commits", "log", PRTabCommits, m.focusPanel != "builds" && m.prTab == PRTabCommits},
			{"4", "files", "steps", PRTabFiles, m.focusPanel != "builds" && m.prTab == PRTabFiles},
		}
	} else {
		tabs = []tabItem{
			{"1", "runs", "builds", "", m.focusPanel == "builds"},
			{"2", "jobs", "jobs", "", m.focusPanel == "jobs"},
			{"3", "steps", "steps", "", m.focusPanel == "steps"},
			{"4", "log", "log", "", m.focusPanel == "log"},
		}
	}
	var sb strings.Builder
	sb.WriteByte(' ')
	x := 1
	for _, t := range tabs {
		lbl := RenderKeycap(t.key, t.name, t.active)
		w := lipgloss.Width(lbl)
		hb := Hitbox{
			Rect:   Rect{X: x, Y: 1, W: w, H: 1},
			Action: HitFocusPanel,
			StrVal: t.panel,
		}
		if t.prTab != "" {
			hb.Action = HitSelectPRTab
			hb.StrVal = string(t.prTab)
		}
		*hits = append(*hits, hb)
		sb.WriteString(lbl)
		sb.WriteString("  ")
		x += w + 2
	}
	return PadRight(sb.String(), width)
}

func (m *Model) renderBuildsPanel(rect Rect, hits *[]Hitbox) string {
	c := m.ctrl
	var noteParts []string
	if c.BranchFilter != "" {
		noteParts = append(noteParts, "only "+c.BranchFilter)
	}
	if c.RunningOnly {
		noteParts = append(noteParts, "running")
	}
	note := strings.Join(noteParts, " · ")
	corner := ""
	if len(c.Builds) > 0 {
		corner = fmt.Sprintf("%d/%d", c.SelectedIndex()+1, len(c.Builds))
	}

	innerW := max(10, rect.W-2)
	innerH := max(1, rect.H-2)
	now := time.Now()
	baseBranch := c.BaseBranch()

	if len(c.Builds) == 0 && !c.LastUpdated.IsZero() {
		msg := "no runs match this filter"
		if c.RunningOnly && c.ActiveCount() == 0 {
			msg = "nothing is running right now"
		}
		padTop := strings.Repeat("\n", max(0, innerH/2-1))
		body := padTop + PadRight("  "+StyleDim.Render(TruncateText(msg, innerW-4)), innerW)
		return RenderPanel("runs", note, corner, ColorDim, rect.W, rect.H, m.focusPanel == "builds", nil, body)
	}

	rowHeights := make([]int, len(c.Builds))
	totalRowsHeight := 0
	selStartY := 0
	selEndY := 0
	for i, b := range c.Builds {
		h := 2
		if github.IsActive(b.State) {
			h = 3
		}
		rowHeights[i] = h
		if b.Key == c.SelectedKey {
			selStartY = totalRowsHeight
			selEndY = totalRowsHeight + h
		}
		totalRowsHeight += h
	}

	// Keep selected build in view.
	if selStartY < m.buildsScroll {
		m.buildsScroll = selStartY
	} else if selEndY > m.buildsScroll+innerH {
		m.buildsScroll = selEndY - innerH
	}
	m.buildsScroll = clampInt(m.buildsScroll, 0, max(0, totalRowsHeight-innerH))

	var allLines []string
	for i, b := range c.Builds {
		current := b.Key == c.SelectedKey
		active := github.IsActive(b.State)
		onMain := b.IsBuild && b.Branch == baseBranch

		elapsed := float64(b.Seconds)
		if active {
			elapsed = max(0.0, float64(now.UnixMilli()-github.Ms(b.StartedAt))/1000.0)
		}
		total := b.Usual
		if current && c.Estimate.Known {
			total = c.Estimate.Total
		}

		marker := " "
		if current {
			marker = StyleAccentBd.Render("▎")
		}
		iconState := b.State
		if b.Failing {
			iconState = "failure"
		}
		icon := StatusIcon(iconState, m.spinner)

		var graph1, graph2, graph3 string
		if onMain {
			graph1 = icon + " "
			graph2 = StyleDim.Render("│") + " "
			graph3 = StyleDim.Render("│") + " "
		} else {
			graph1 = StyleDim.Render("├─") + icon + " "
			graph2 = StyleDim.Render("│ ") + "  "
			graph3 = StyleDim.Render("│ ") + "  "
		}
		textStart := 3
		if !onMain {
			textStart = 5
		}

		agoStr := FormatAgo(b.StartedAt, now)
		titleMax := max(4, innerW-textStart-lipgloss.Width(agoStr)-2)
		titleStr := TruncateText(b.Title, titleMax)
		titleStyled := StyleDim.Render(titleStr)
		if onMain || current {
			titleStyled = StyleText.Render(titleStr)
		}
		if current {
			titleStyled = StyleBold.Render(titleStr)
		}
		gap1 := max(1, innerW-textStart-lipgloss.Width(titleStr)-lipgloss.Width(agoStr))
		line1 := marker + graph1 + titleStyled + strings.Repeat(" ", gap1) + StyleDim.Render(agoStr)

		var timeStr string
		timeStyle := StyleDim
		switch {
		case !active:
			timeStr = FormatDuration(float64(b.Seconds))
		case total > elapsed+3:
			rem := math.Round((total-elapsed)/10.0) * 10.0
			timeStr = "~" + FormatDuration(rem) + " left"
			timeStyle = StyleAccent
		default:
			timeStr = FormatDuration(elapsed)
			timeStyle = StyleAccent
		}

		brLabel := strings.Join(b.Workflows, ", ")
		subSuffix := " · " + b.Event
		brStyle := StyleDim
		if b.IsBuild {
			brLabel = b.Branch
			subSuffix = " · " + b.SHA
			if onMain {
				brStyle = StyleAccentBd
			} else {
				brStyle = StyleInfo
			}
		}
		brMax := max(4, innerW-textStart-lipgloss.Width(subSuffix)-lipgloss.Width(timeStr)-2)
		brTrunc := TruncateText(brLabel, brMax)
		subLeft := brStyle.Render(brTrunc) + StyleDim.Render(subSuffix)
		gap2 := max(1, innerW-textStart-lipgloss.Width(brTrunc)-lipgloss.Width(subSuffix)-lipgloss.Width(timeStr))
		line2 := marker + graph2 + subLeft + strings.Repeat(" ", gap2) + timeStyle.Render(timeStr)

		rowStartLine := len(allLines)
		allLines = append(allLines, line1, line2)
		if active {
			barCells := max(4, innerW-textStart-1)
			fillColor := ColorAccent
			if b.Failing {
				fillColor = ColorBad
			}
			bar := RenderEtaBar(barCells, true, elapsed, total, 0, 0, fillColor, m.spinner)
			line3 := marker + graph3 + bar
			allLines = append(allLines, line3)
		}

		// Map visible lines of this row to hitboxes.
		for l := rowStartLine; l < rowStartLine+rowHeights[i]; l++ {
			visY := l - m.buildsScroll
			if visY >= 0 && visY < innerH {
				*hits = append(*hits, Hitbox{
					Rect:   Rect{X: rect.X + 1, Y: rect.Y + 1 + visY, W: innerW, H: 1},
					Action: HitSelectBuild,
					StrVal: b.Key,
				})
			}
		}
	}

	endLine := min(len(allLines), m.buildsScroll+innerH)
	visible := strings.Join(allLines[m.buildsScroll:endLine], "\n")
	return RenderPanel("runs", note, corner, ColorDim, rect.W, rect.H, m.focusPanel == "builds", nil, visible)
}

func (m *Model) headlineAndBasis() (headline, basis string, headColor color.Color) {
	c := m.ctrl
	build, ok := c.SelectedBuild()
	if !ok {
		return "", "", ColorDim
	}
	e := c.Estimate
	active := github.IsActive(build.State)
	if !active {
		took := FormatDuration(float64(build.Seconds))
		switch build.State {
		case "success":
			headline = "Passed in " + took
		case "failure":
			headline = "Failed after " + took
		case "cancelled":
			headline = "Cancelled after " + took
		case "skipped":
			headline = "Skipped"
		default:
			headline = "Finished in " + took
		}
		headColor = StateColor(build.State)
	} else {
		switch {
		case !e.Known:
			headline = "Running for " + FormatDuration(e.Elapsed)
			headColor = ColorAccent
		case e.Late:
			headline = "Taking longer than usual"
			headColor = ColorWarn
		case e.Remaining < 3:
			headline = "Any moment now"
			headColor = ColorAccent
		default:
			headline = "About " + FormatDuration(float64(e.RemainingRounded)) + " left"
			headColor = ColorAccent
		}
		if build.Failing {
			headColor = ColorBad
		}
	}

	usually := ""
	if e.UsualKnown {
		usually = "usually " + FormatDuration(e.Usual)
		if e.UsualHigh-e.UsualLow >= 2 {
			usually += fmt.Sprintf(", between %s and %s", FormatDuration(e.UsualLow), FormatDuration(e.UsualHigh))
		}
	}
	if !active {
		if !e.UsualKnown {
			return headline, "", headColor
		}
		delta := float64(build.Seconds) - e.Usual
		compared := ""
		if build.State == "success" {
			switch {
			case math.Abs(delta) < max(5.0, e.Usual*0.05):
				compared = " · about as long as usual"
			case delta > 0:
				compared = " · " + FormatDuration(delta) + " slower than usual"
			default:
				compared = " · " + FormatDuration(-delta) + " faster than usual"
			}
		}
		return headline, usually + compared, headColor
	}

	switch {
	case !e.Known:
		basis = "no estimate yet: fewer than three earlier builds like this one have passed"
	case e.Late:
		basis = fmt.Sprintf("%s so far, %s over the usual", FormatDuration(e.Elapsed), FormatDuration(e.Over))
	case e.Basis == "jobs":
		prefix := "this one "
		if e.UsualKnown {
			prefix = "usually " + FormatDuration(e.Usual) + " · this one "
		}
		basis = fmt.Sprintf("%sbetween %s and %s, going by the jobs of the last %d builds like it",
			prefix, FormatDuration(e.Low), FormatDuration(e.High), e.Samples)
	default:
		basis = fmt.Sprintf("%s, going by %d earlier builds", usually, e.Samples)
	}
	return headline, basis, headColor
}

func (m *Model) renderBuildPanel(rect Rect, hits *[]Hitbox) string {
	c := m.ctrl
	build, ok := c.SelectedBuild()
	if !ok {
		return RenderPanel("run", "", "", ColorDim, rect.W, rect.H, false, nil, "")
	}
	base := c.BaseBranch()
	var noteParts []string
	if build.Branch != "" {
		noteParts = append(noteParts, build.Branch)
	}
	if build.Branch != base && base != "" {
		noteParts = append(noteParts, "not on "+base)
	}
	if build.SHA != "" {
		noteParts = append(noteParts, build.SHA)
	}
	note := strings.Join(noteParts, " · ")
	corner := build.State
	cornerColor := StateColor(build.State)
	if build.Failing {
		corner = "failing"
		cornerColor = ColorBad
	}

	innerW := max(20, rect.W-2)
	now := time.Now()
	headline, basis, headColor := m.headlineAndBasis()

	// Row 1: Title + Headline
	iconState := build.State
	if build.Failing {
		iconState = "failure"
	}
	headStyled := lipgloss.NewStyle().Foreground(headColor).Bold(true).Render(headline)
	headW := lipgloss.Width(headStyled)
	titleMax := max(8, innerW-headW-4)
	titleStr := StatusIcon(iconState, m.spinner) + " " + StyleBold.Render(TruncateText(build.Title, titleMax))
	gap1 := max(1, innerW-lipgloss.Width(titleStr)-headW)
	row1 := titleStr + strings.Repeat(" ", gap1) + headStyled

	// Row 2: Metadata + linked PR badge + failing warning
	var metaParts []string
	for _, p := range []string{build.Event, build.Actor, strings.Join(build.Workflows, " + ")} {
		if p != "" {
			metaParts = append(metaParts, p)
		}
	}
	if ago := FormatAgo(build.StartedAt, now); ago != "" {
		metaParts = append(metaParts, "started "+ago)
	}
	failWarn := ""
	if build.Failing {
		failWarn = StyleBad.Render("a job has already failed; the rest is finishing")
	}
	prBtn := ""
	if pr, stage, linked := c.LinkedPRForBuild(build); linked {
		stageLbl := "checks"
		if stage == github.StagePostMerge {
			stageLbl = "post-merge"
		}
		prBtn = RenderKeycap("v", fmt.Sprintf("PR #%d %s", pr.PR.Number, stageLbl), false)
	}

	rightParts := ""
	switch {
	case prBtn != "" && failWarn != "":
		rightParts = failWarn + " " + prBtn
	case prBtn != "":
		rightParts = prBtn
	default:
		rightParts = failWarn
	}
	metaMax := max(8, innerW-lipgloss.Width(rightParts)-4)
	metaStr := "  " + StyleDim.Render(TruncateText(strings.Join(metaParts, " · "), metaMax))
	if lipgloss.Width(metaStr)+lipgloss.Width(rightParts)+1 > innerW && prBtn != "" && failWarn != "" {
		rightParts = prBtn
		metaMax = max(8, innerW-lipgloss.Width(rightParts)-4)
		metaStr = "  " + StyleDim.Render(TruncateText(strings.Join(metaParts, " · "), metaMax))
	}
	gap2 := max(1, innerW-lipgloss.Width(metaStr)-lipgloss.Width(rightParts))
	row2 := metaStr + strings.Repeat(" ", gap2) + rightParts
	if prBtn != "" {
		prX := rect.X + 1 + lipgloss.Width(metaStr) + gap2
		if rightParts != prBtn {
			prX += lipgloss.Width(failWarn) + 1
		}
		*hits = append(*hits, Hitbox{
			Rect:   Rect{X: prX, Y: rect.Y + 2, W: lipgloss.Width(prBtn), H: 1},
			Action: HitToggleView,
		})
	}

	lines := []string{row1, row2}
	lines = append(lines, m.renderBuildMetricsRows(rect, build, basis, len(lines), true, hits)...)
	return RenderPanel("run", note, corner, cornerColor, rect.W, rect.H, false, nil, strings.Join(lines, "\n"))
}

func (m *Model) renderBuildMetricsRows(rect Rect, build github.Build, basis string, rowOffset int, showPrev bool, hits *[]Hitbox) []string {
	c := m.ctrl
	innerW := max(20, rect.W-2)
	now := time.Now()

	// ETA bar + Sparkline
	e := c.Estimate
	sparkVisible := len(c.History) > 1
	sparkStr := ""
	sparkW := 0
	if sparkVisible {
		typical := 0.0
		if e.UsualKnown {
			typical = e.Usual
		}
		sparkStr = RenderSparkline(c.History, e.Elapsed, typical)
		sparkW = lipgloss.Width(sparkStr)
	}
	barCells := max(8, innerW-sparkW-2)
	if sparkVisible {
		barCells = max(8, innerW-sparkW-3)
	}
	typBar := 0.0
	lowBar, highBar := e.UsualLow, e.UsualHigh
	if e.Active {
		if e.Known {
			typBar = e.Total
		}
		lowBar, highBar = e.Low, e.High
	} else if e.UsualKnown {
		typBar = e.Usual
	}
	fillColor := StateColor(build.State)
	if build.Failing {
		fillColor = ColorBad
	}
	etaBar := RenderEtaBar(barCells, e.Active, e.Elapsed, typBar, lowBar, highBar, fillColor, m.spinner)
	row3 := etaBar
	if sparkVisible {
		gap3 := max(2, innerW-lipgloss.Width(etaBar)-sparkW)
		sparkX := rect.X + 1 + lipgloss.Width(etaBar) + gap3
		if c.View == app.ViewRuns {
			for i, pt := range c.History {
				*hits = append(*hits, Hitbox{
					Rect:   Rect{X: sparkX + i, Y: rect.Y + 1 + rowOffset, W: 1, H: 1},
					Action: HitSelectBuild,
					StrVal: pt.Key,
				})
			}
		}
		row3 = etaBar + strings.Repeat(" ", gap3) + sparkStr
	}

	// so far + basis + earlier builds
	soFarStr := ""
	if e.Active {
		soFarStr = FormatDuration(e.Elapsed) + " so far"
	}
	earlierLbl := ""
	if sparkVisible {
		earlierLbl = StyleDim.Render("earlier builds")
	}
	basisMax := max(8, innerW-lipgloss.Width(soFarStr)-lipgloss.Width(earlierLbl)-4)
	basisStr := StyleDim.Render(TruncateText(basis, basisMax))
	var row4 string
	if e.Active {
		left4 := soFarStr
		midGap := max(1, innerW-lipgloss.Width(left4)-lipgloss.Width(basisStr)-lipgloss.Width(earlierLbl)-2)
		if earlierLbl != "" {
			row4 = left4 + strings.Repeat(" ", midGap) + basisStr + "  " + earlierLbl
		} else {
			row4 = left4 + strings.Repeat(" ", midGap+2) + basisStr
		}
	} else {
		gap4 := max(1, innerW-lipgloss.Width(basisStr)-lipgloss.Width(earlierLbl))
		row4 = basisStr + strings.Repeat(" ", gap4) + earlierLbl
	}

	lines := []string{row3, row4}

	// previous main comparison
	if showPrev && c.Previous.Present {
		prev := c.Previous
		yPrev := rect.Y + 1 + rowOffset + len(lines)
		verb := "took "
		switch prev.State {
		case "success":
			verb = "passed in "
		case "failure":
			verb = "failed after "
		case "cancelled":
			verb = "cancelled after "
		}
		prevPrefix := StyleDim.Render("before, "+prev.Branch+" ") + StatusIcon(prev.State, m.spinner) + " "
		prevTitle := TruncateText(prev.Title, max(10, innerW/4)) + " "
		prevMeta := StyleDim.Render(prev.SHA + " " + verb + FormatDuration(float64(prev.Seconds)) + " · " + FormatAgo(prev.StartedAt, now))

		var noteText string
		noteStyle := StyleDim
		if !prev.Ready {
			noteText = " · fetching its jobs…"
		} else {
			parts := append([]string(nil), prev.Notes...)
			if len(parts) > 3 {
				parts = parts[:3]
			}
			if prev.Notable && build.State == "success" && prev.State == "success" {
				sign := "−"
				word := " faster"
				if prev.Delta > 0 {
					sign = "+"
					word = " slower"
				}
				parts = append([]string{"this build " + sign + FormatDuration(math.Abs(prev.Delta)) + word}, parts...)
			}
			for _, p := range parts {
				if strings.HasSuffix(p, " broke") {
					noteStyle = StyleBadBd
					break
				}
				if strings.HasSuffix(p, " slower") {
					noteStyle = StyleWarn
				}
			}
			if len(parts) == 0 && len(c.Jobs) > 0 {
				noteText = " · no job stands out"
			} else if len(parts) > 0 {
				noteText = " · " + strings.Join(parts, ", ")
			}
		}

		btns := ""
		var backBtn, goBtn string
		if c.View == app.ViewRuns {
			if came := c.CameFromTitle(); came != "" {
				backBtn = RenderKeycap("B", "back to "+TruncateText(came, 18), false)
			}
			goBtn = RenderKeycap("b", "go to it", false)
			if backBtn != "" {
				btns = backBtn + " " + goBtn
			} else {
				btns = goBtn
			}
		}

		leftFixed := prevPrefix + prevTitle + prevMeta
		availNote := max(0, innerW-lipgloss.Width(leftFixed)-lipgloss.Width(btns)-2)
		rowLeft := leftFixed + noteStyle.Render(TruncateText(noteText, availNote))
		gap5 := max(1, innerW-lipgloss.Width(rowLeft)-lipgloss.Width(btns))
		row5 := rowLeft + strings.Repeat(" ", gap5) + btns

		if c.View == app.ViewRuns {
			goX := rect.X + 1 + lipgloss.Width(rowLeft) + gap5
			if backBtn != "" {
				bw := lipgloss.Width(backBtn)
				*hits = append(*hits, Hitbox{Rect: Rect{X: goX, Y: yPrev, W: bw, H: 1}, Action: HitCameFrom})
				*hits = append(*hits, Hitbox{Rect: Rect{X: goX + bw + 1, Y: yPrev, W: lipgloss.Width(goBtn), H: 1}, Action: HitPrevious})
			} else {
				*hits = append(*hits, Hitbox{Rect: Rect{X: goX, Y: yPrev, W: lipgloss.Width(goBtn), H: 1}, Action: HitPrevious})
			}
			*hits = append(*hits, Hitbox{Rect: Rect{X: rect.X + 1, Y: yPrev, W: max(1, goX-rect.X-1), H: 1}, Action: HitPrevious})
		}
		lines = append(lines, row5)
	}
	return lines
}

func (m *Model) renderJobsPanel(rect Rect, hits *[]Hitbox) string {
	c := m.ctrl
	counts := make(map[string]int)
	for _, j := range c.Jobs {
		counts[j.State]++
	}
	var parts []string
	for _, pair := range []struct{ st, lbl string }{
		{"failure", "failed"},
		{"running", "running"},
		{"queued", "queued"},
		{"pending", "to come"},
		{"success", "passed"},
	} {
		if n := counts[pair.st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, pair.lbl))
		}
	}
	innerW := max(10, rect.W-2)
	innerH := max(1, rect.H-2)
	body, rowHits := RenderJobsTimeline(c.Jobs, c.Estimate, c.Previous, c.SelectedJobID, innerW, innerH, m.jobsScroll, m.spinner)
	for _, rh := range rowHits {
		*hits = append(*hits, Hitbox{
			Rect:   Rect{X: rect.X + 1, Y: rect.Y + 1 + rh.RelY, W: innerW, H: 1},
			Action: HitSelectJob,
			IntVal: rh.JobID,
		})
	}
	return RenderPanel("jobs", strings.Join(parts, ", "), "", ColorDim, rect.W, rect.H, m.focusPanel == "jobs", nil, body)
}

func (m *Model) renderStepsPanel(rect Rect, hits *[]Hitbox, readingStep int) string {
	c := m.ctrl
	job, hasJob := c.SelectedJob()
	note := ""
	if hasJob {
		note = job.Name
	}
	corner := ""
	if len(c.Steps) > 0 {
		corner = fmt.Sprintf("%d", len(c.Steps))
	}

	innerW := max(8, rect.W-2)
	innerH := max(1, rect.H-2)
	activeStep := c.SelectedStep
	if activeStep < 0 {
		activeStep = readingStep
	}
	if activeStep >= 0 {
		if activeStep < m.stepsScroll {
			m.stepsScroll = activeStep
		} else if activeStep >= m.stepsScroll+innerH {
			m.stepsScroll = activeStep - innerH + 1
		}
	}
	m.stepsScroll = clampInt(m.stepsScroll, 0, max(0, len(c.Steps)-innerH))

	now := time.Now()
	var lines []string
	endIdx := min(len(c.Steps), m.stepsScroll+innerH)
	for idx := m.stepsScroll; idx < endIdx; idx++ {
		s := c.Steps[idx]
		current := idx == activeStep
		reachable := s.Line >= 0 || s.Pending
		marker := " "
		if current {
			marker = StyleAccentBd.Render("▎")
		}
		icon := StatusIcon(s.State, m.spinner)

		dur := ""
		durStyle := StyleDim
		if s.State == "running" {
			durStyle = StyleAccent
			elapsed := float64(max(0, int(now.UnixMilli()-github.Ms(s.StartedAt))/1000))
			dur = FormatDuration(elapsed)
			if s.Usual >= 2 {
				dur += "/~" + FormatDuration(s.Usual)
			}
		} else if s.Seconds >= 1 {
			dur = FormatDuration(float64(s.Seconds))
		}

		nameMax := max(4, innerW-lipgloss.Width(dur)-5)
		nameTrunc := TruncateText(s.Name, nameMax)
		nameStyle := StyleText
		switch s.State {
		case "failure":
			nameStyle = StyleBadBd
		case "running":
			nameStyle = StyleAccent
		case "skipped", "queued":
			nameStyle = StyleDim
		}
		if current {
			nameStyle = nameStyle.Bold(true)
		}
		gap := max(1, innerW-3-lipgloss.Width(nameTrunc)-lipgloss.Width(dur)-1)
		line := marker + icon + " " + nameStyle.Render(nameTrunc) + strings.Repeat(" ", gap) + durStyle.Render(dur)
		lines = append(lines, line)

		if reachable {
			*hits = append(*hits, Hitbox{
				Rect:   Rect{X: rect.X + 1, Y: rect.Y + 1 + (idx - m.stepsScroll), W: innerW, H: 1},
				Action: HitSelectStep,
				IntVal: int64(idx),
			})
		}
	}
	return RenderPanel("steps", note, corner, ColorDim, rect.W, rect.H, m.focusPanel == "steps", nil, strings.Join(lines, "\n"))
}

func (m *Model) renderLogPanel(rect Rect, hits *[]Hitbox) (string, int) {
	c := m.ctrl
	job, hasJob := c.SelectedJob()
	innerW := max(10, rect.W-2)
	innerH := max(3, rect.H-2)

	// Build display rows first so readingStep can be fed back to steps panel if needed.
	// Action bar takes 1 line.
	var topLines []string
	var actionItems []struct {
		text   string
		action HitAction
	}
	actionItems = append(actionItems, struct {
		text   string
		action HitAction
	}{RenderKeycap("c", "copy link", true), HitCopyLink})
	if len(c.Failures) > 0 {
		failLbl := "go to failure"
		if len(c.Failures) > 1 {
			failLbl = "next failure"
		}
		actionItems = append(actionItems,
			struct {
				text   string
				action HitAction
			}{RenderKeycap("y", "copy failure", false), HitCopyFailure},
			struct {
				text   string
				action HitAction
			}{RenderKeycap("e", failLbl, false), HitSelectFailure},
		)
	}
	if scope, ok := c.CurrentRerunScope(); ok && scope.CanRerunFailed() {
		actionItems = append(actionItems, struct {
			text   string
			action HitAction
		}{RenderKeycap("R", "rerun", false), HitOpenRerunModal})
	}
	tallLbl := "tall log"
	if m.tall {
		tallLbl = "show run"
	}
	actionItems = append(actionItems,
		struct {
			text   string
			action HitAction
		}{RenderKeycap("o", "open on github", false), HitOpenGitHub},
		struct {
			text   string
			action HitAction
		}{RenderToggle("w", "wrap", m.wrap, true), HitToggleWrap},
		struct {
			text   string
			action HitAction
		}{RenderKeycap("z", tallLbl, false), HitToggleTall},
	)
	if !m.logFollow && hasJob && job.State == "running" {
		actionItems = append(actionItems, struct {
			text   string
			action HitAction
		}{RenderKeycap("end", "follow the log", true), HitFollowEnd})
	}

	var barBuf strings.Builder
	bx := rect.X + 1
	for _, it := range actionItems {
		w := lipgloss.Width(it.text)
		if bx-rect.X-1+w > innerW && bx > rect.X+1 {
			break
		}
		*hits = append(*hits, Hitbox{
			Rect:   Rect{X: bx, Y: rect.Y + 1, W: w, H: 1},
			Action: it.action,
		})
		barBuf.WriteString(it.text)
		barBuf.WriteByte(' ')
		bx += w + 1
	}
	topLines = append(topLines, barBuf.String())

	// Failure summary box.
	if len(c.Failures) > 0 {
		failedStepName := ""
		for _, s := range c.Steps {
			if s.State == "failure" {
				failedStepName = s.Name
				break
			}
		}
		noun := fmt.Sprintf("%d failures", len(c.Failures))
		if len(c.Failures) == 1 {
			noun = "1 failure"
		}
		hdr := noun
		if failedStepName != "" {
			hdr += " in " + failedStepName
		}
		topLines = append(topLines, StyleBad.Render("▎ ")+"✗ "+StyleBadBd.Render(TruncateText(hdr, innerW-5)))

		limit := min(4, len(c.Failures))
		for i := range limit {
			f := c.Failures[i]
			yRow := rect.Y + 1 + len(topLines)
			locPart := ""
			if f.Location != "" {
				locPart = StyleBad.Render(f.Location) + "  "
			}
			desc := f.Title
			if f.Detail != "" {
				desc += " · " + f.Detail
			}
			availDesc := max(6, innerW-lipgloss.Width(locPart)-4)
			descTrunc := TruncateText(desc, availDesc)
			rowStr := StyleBad.Render("▎ ") + locPart + StyleText.Render(descTrunc)
			if i == m.failureIndex {
				rowStr = StyleBad.Render("▎ ") + StyleSelected.Render(TruncateText(strings.TrimSpace(f.Location+"  "+desc), innerW-3))
			}
			topLines = append(topLines, rowStr)
			*hits = append(*hits, Hitbox{
				Rect:   Rect{X: rect.X + 1, Y: yRow, W: innerW, H: 1},
				Action: HitSelectFailure,
				IntVal: int64(i),
			})
		}
		if len(c.Failures) > 4 {
			topLines = append(topLines, StyleBad.Render("▎ ")+StyleDim.Render(fmt.Sprintf("and %d more: [e] walks through all of them", len(c.Failures)-4)))
		}
	}

	viewH := max(1, innerH-len(topLines))
	rows := m.buildLogRows(innerW)

	// Apply any pending log navigation (reset / jump to failure / step / follow).
	if m.pendingJump != nil {
		m.applyPendingLogJump(rows, viewH)
	}
	if m.logFollow {
		m.logScroll = max(0, len(rows)-viewH)
	}
	m.logScroll = clampInt(m.logScroll, 0, max(0, len(rows)-viewH))

	readingStep := -1
	if len(rows) > 0 && len(c.LogLines) > 0 {
		topIdx := clampInt(m.logScroll, 0, len(rows)-1)
		if rows[topIdx].LineIdx >= 0 {
			readingStep = c.StepAt(rows[topIdx].LineIdx)
		} else {
			readingStep = c.StepAt(len(c.LogLines) - 1)
		}
	}

	note := ""
	if hasJob {
		note = job.Name
		stepIdx := c.SelectedStep
		if stepIdx < 0 {
			stepIdx = readingStep
		}
		if stepIdx >= 0 && stepIdx < len(c.Steps) {
			note += " › " + c.Steps[stepIdx].Name
		}
	}
	corner := ""
	if len(c.LogLines) > 0 {
		corner = fmt.Sprintf("%d lines", len(c.LogLines))
	}

	var logBodyLines []string
	if len(rows) == 0 && c.LogStatus != "" {
		pad := max(0, viewH/2-1)
		for range pad {
			logBodyLines = append(logBodyLines, "")
		}
		msg := TruncateText(c.LogStatus, innerW-4)
		leftPad := max(0, (innerW-lipgloss.Width(msg))/2)
		logBodyLines = append(logBodyLines, strings.Repeat(" ", leftPad)+StyleDim.Render(msg))
	} else {
		endRow := min(len(rows), m.logScroll+viewH)
		for r := m.logScroll; r < endRow; r++ {
			logBodyLines = append(logBodyLines, rows[r].Rendered)
		}
	}

	fullBody := strings.Join(append(topLines, logBodyLines...), "\n")
	m.lastLogRows = len(rows)
	m.lastLogViewH = viewH
	m.lastReadingStep = readingStep
	return RenderPanel("log", note, corner, ColorDim, rect.W, rect.H, m.focusPanel == "log", nil, fullBody), readingStep
}

func (m *Model) buildLogRows(width int) []LogDisplayRow {
	c := m.ctrl
	if len(c.LogLines) == 0 && c.LogPending == "" {
		return nil
	}
	const timeColW = 9 // "15:26:21 "
	textW := max(10, width-timeColW-2)

	var rows []LogDisplayRow
	for i, line := range c.LogLines {
		if stepName, ok := c.StepHeadings[i]; ok && stepName != "" {
			title := " " + stepName + " "
			ruleRight := max(2, width-timeColW-lipgloss.Width(title))
			hdr := strings.Repeat(" ", timeColW-1) + StyleDim.Render("──") + StyleAccentBd.Render(title) + StyleDim.Render(strings.Repeat("─", ruleRight))
			rows = append(rows, LogDisplayRow{
				LineIdx:  i,
				Heading:  stepName,
				Rendered: hdr,
			})
		}

		mark := c.LineMarks[i]
		edge := "  "
		if mark > app.MarkNone {
			edge = StyleBad.Render("▎ ")
		}

		prefix := ""
		style := StyleText
		switch line.Kind {
		case github.KindGroup:
			prefix = "▸ "
			style = StyleAccentBd
		case github.KindError:
			prefix = "error: "
			style = StyleBadBd
		case github.KindWarning:
			prefix = "warning: "
			style = StyleWarn
		case github.KindCommand, github.KindNotice:
			style = StyleInfo
		}
		if mark == app.MarkFailureLine {
			style = StyleBadBd
		}
		highlighted := i == m.logHighlight
		if highlighted {
			style = StyleSelected
		}

		content := prefix + line.Text
		var wrapped []string
		if m.wrap {
			wrapped = wrapPlain(content, textW)
		} else {
			wrapped = []string{ansi.Truncate(content, textW, "…")}
		}
		for wi, seg := range wrapped {
			tCol := strings.Repeat(" ", timeColW)
			if wi == 0 && line.Time != "" {
				tCol = StyleDim.Render(PadRight(line.Time, timeColW))
			}
			rows = append(rows, LogDisplayRow{
				LineIdx:     i,
				Highlighted: highlighted,
				Rendered:    edge + tCol + style.Render(seg),
			})
		}
	}

	if c.LogPending != "" {
		title := " " + StatusIcon("running", m.spinner) + " " + StyleAccentBd.Render(c.LogPending) + " "
		ruleRight := max(2, width-timeColW-lipgloss.Width(title))
		hdr := strings.Repeat(" ", timeColW-1) + StyleDim.Render("──") + title + StyleDim.Render(strings.Repeat("─", ruleRight))
		rows = append(rows,
			LogDisplayRow{LineIdx: -1, Pending: true, Rendered: hdr},
			LogDisplayRow{LineIdx: -1, Pending: true, IsNote: true, Rendered: strings.Repeat(" ", timeColW+2) + StyleDim.Render("GitHub shows the log of a step once the step is done")},
		)
	}
	return rows
}

func wrapPlain(s string, width int) []string {
	if width <= 1 || s == "" {
		return []string{s}
	}
	if lipgloss.Width(s) <= width {
		return []string{s}
	}
	wrapped := ansi.Hardwrap(s, width, true)
	return strings.Split(wrapped, "\n")
}
