package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// RenderReviewModal renders the centered confirmation modal for submitting a PR review ([A]).
func RenderReviewModal(bg string, p github.PRPipeline, eventIdx int, comment string, draftCount int, selfPR, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 48, 76)
	modalH := clampInt(termH-6, 14, 17)
	innerW := modalW - 2

	events := []struct {
		code  string
		label string
		style lipgloss.Style
	}{
		{github.ReviewApprove, "Approve", StyleOK},
		{github.ReviewRequestChanges, "Request Changes", StyleBad},
		{github.ReviewComment, "Comment", StyleAccent},
	}
	eventIdx = clampInt(eventIdx, 0, len(events)-1)

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title), innerW-2)))
	meta := fmt.Sprintf(" %s → %s · +%d -%d (%d files)", p.PR.HeadRef, p.PR.BaseRef, p.PR.Additions, p.PR.Deletions, p.PR.ChangedFiles)
	if draftCount > 0 {
		meta += fmt.Sprintf(" · %d inline comment(s) attached", draftCount)
	}
	lines = append(lines, StyleDim.Render(TruncateText(meta, innerW-1)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	var choices []string
	for i, ev := range events {
		radio := "○"
		lbl := StyleDim.Render(ev.label)
		if i == eventIdx {
			radio = ev.style.Render("●")
			lbl = ev.style.Bold(true).Render(ev.label)
		}
		choices = append(choices, fmt.Sprintf("[%d] %s %s", i+1, radio, lbl))
	}
	lines = append(lines, " "+strings.Join(choices, "   "))
	if selfPR {
		lines = append(lines, " "+StyleInfo.Render("self-authored PR: GitHub only allows [3] Comment"))
	} else {
		lines = append(lines, "")
	}

	prompt := comment + StyleAccentBd.Render("█")
	if comment == "" {
		prompt = StyleDim.Render("optional PR-level review summary (use [i] on diff for line comments)")
	}
	lines = append(lines, " "+StyleAccentBd.Render(">")+" "+TruncateText(prompt, innerW-4))
	lines = append(lines, "")

	footer := RenderKeycap("Enter", "submit "+strings.ToLower(events[eventIdx].label), true) + "   " +
		RenderKeycap("Tab", "switch action", false) + "   " +
		RenderKeycap("Ctrl+E", "editor", false)
	if draftCount > 0 {
		footer += "   " + RenderKeycap("Ctrl+X", "discard", false)
	}
	footer += "   " + RenderKeycap("Esc", "cancel", false)
	if busy {
		footer = StyleAccent.Render("submitting review…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel(fmt.Sprintf("review #%d", p.PR.Number), "", "esc cancels", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// InlineCommentMode selects whether an inline modal posts a reply, a new comment, or stages a review draft.
type InlineCommentMode int

const (
	InlineModePost InlineCommentMode = iota
	InlineModeDraft
	InlineModeReply
)

// RenderInlineCommentModal renders the centered modal for adding/replying to an inline comment ([i]).
func RenderInlineCommentModal(bg string, p github.PRPipeline, target github.PRComment, replyThread *github.PRComment, body string, mode InlineCommentMode, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 82)
	modalH := clampInt(termH-6, 14, 17)
	innerW := modalW - 2

	loc := fmt.Sprintf(" %s : L%d (%s)", target.Path, target.Line, target.Side)
	if target.StartLine > 0 && target.StartLine != target.Line {
		loc = fmt.Sprintf(" %s : L%d–L%d (%s)", target.Path, target.StartLine, target.Line, target.Side)
	}

	title := "inline comment"
	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("PR #%d inline comment", p.PR.Number), innerW-2)))
	lines = append(lines, StyleInfo.Render(TruncateText(loc, innerW-1)))
	if replyThread != nil {
		title = "reply to thread"
		snippet := strings.ReplaceAll(strings.TrimSpace(replyThread.Body), "\n", " ")
		lines = append(lines, StyleDim.Render(TruncateText(fmt.Sprintf(" ↳ @%s: %s", replyThread.Author, snippet), innerW-1)))
	}
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	type opt struct {
		mode  InlineCommentMode
		label string
	}
	opts := []opt{
		{InlineModePost, "Post comment now"},
		{InlineModeDraft, "Add to pending review ([A])"},
	}
	if replyThread != nil {
		opts = []opt{
			{InlineModeReply, "Reply to thread"},
			{InlineModePost, "New comment"},
			{InlineModeDraft, "Pending review ([A])"},
		}
	}
	var pills []string
	for _, o := range opts {
		radio, lbl := "○", StyleDim.Render(o.label)
		if mode == o.mode {
			radio, lbl = "●", StyleAccentBd.Render(o.label)
		}
		pills = append(pills, StyleAccentBd.Render(radio)+" "+lbl)
	}
	lines = append(lines, " "+strings.Join(pills, "   "))
	lines = append(lines, "")

	prompt := body + StyleAccentBd.Render("█")
	if body == "" {
		prompt = StyleDim.Render("type your comment…")
	}
	lines = append(lines, " "+StyleAccentBd.Render(">")+" "+TruncateText(prompt, innerW-4))
	lines = append(lines, "")

	actionLbl := "post comment"
	switch mode {
	case InlineModeDraft:
		actionLbl = "add to draft"
	case InlineModeReply:
		actionLbl = "post reply"
	}
	footer := RenderKeycap("Enter", actionLbl, true) + "   " +
		RenderKeycap("Tab", "switch mode", false) + "   " +
		RenderKeycap("Ctrl+E", "editor", false) + "   " +
		RenderKeycap("Esc", "cancel", false)
	if busy {
		footer = StyleAccent.Render("submitting comment…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel(title, "", "esc cancels", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderMergeModal renders the centered confirmation modal for merging a PR ([M]).
func RenderMergeModal(bg string, p github.PRPipeline, baseBuild *github.Build, policy github.RepoMergePolicy, methodIdx int, commitTitle string, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 82)
	modalH := clampInt(termH-6, 14, 19)
	innerW := modalW - 2

	methods := policy.AllowedMethods()
	methodIdx = clampInt(methodIdx, 0, len(methods)-1)

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title), innerW-2)))
	lines = append(lines, StyleDim.Render(TruncateText(fmt.Sprintf(" %s → %s · author: %s", p.PR.HeadRef, p.PR.BaseRef, p.PR.Author), innerW-1)))

	// Readiness summary
	checksState := "none"
	if p.HasChecks {
		checksState = p.Checks.State
	}
	mergeable := p.PR.Mergeable
	if mergeable == "" {
		mergeable = "UNKNOWN"
	}
	review := p.PR.ReviewDecision
	if review == "" {
		review = "NONE"
	}
	readiness := fmt.Sprintf(" checks: %s · review: %s · mergeable: %s", checksState, review, mergeable)
	if p.PR.MergeStateStatus != "" && p.PR.MergeStateStatus != "UNKNOWN" {
		readiness += " · state: " + p.PR.MergeStateStatus
	}
	if mergeable == "CONFLICTING" {
		lines = append(lines, StyleBadBd.Render(TruncateText(" ⚠ CONFLICTING — press [X] to resolve conflicts in isolated worktree", innerW-1)))
	} else if p.HasChecks && p.Checks.State == "failure" {
		lines = append(lines, StyleBad.Render(TruncateText(" ⚠"+readiness, innerW-1)))
	} else {
		lines = append(lines, StyleDim.Render(TruncateText(readiness, innerW-1)))
	}

	baseFailing := baseBuild != nil && (baseBuild.State == "failure" || baseBuild.Failing)
	if p.PR.IsBehind() && mergeable != "CONFLICTING" {
		lines = append(lines, StyleAccentBd.Render(TruncateText(fmt.Sprintf(" ⚠ branch is behind %s — checks ran on an older base ([U] update)", p.PR.BaseRef), innerW-1)))
	}
	if baseFailing {
		lines = append(lines, StyleBadBd.Render(TruncateText(fmt.Sprintf(" ⚠ base branch %s (%s) is failing — post-merge CI may fail", p.PR.BaseRef, baseBuild.SHA), innerW-1)))
	} else if baseBuild != nil && github.IsActive(baseBuild.State) {
		lines = append(lines, StyleWarn.Render(TruncateText(fmt.Sprintf(" • base branch %s (%s) build is running", p.PR.BaseRef, baseBuild.SHA), innerW-1)))
	}
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	var methodPills []string
	for i, m := range methods {
		radio := "○"
		lbl := StyleDim.Render(m)
		if i == methodIdx {
			radio = StyleAccentBd.Render("●")
			lbl = StyleAccentBd.Render(m)
		}
		methodPills = append(methodPills, fmt.Sprintf("[%d] %s %s", i+1, radio, lbl))
	}
	lines = append(lines, " method: "+strings.Join(methodPills, "   "))
	lines = append(lines, "")

	prompt := commitTitle + StyleAccentBd.Render("█")
	if commitTitle == "" {
		prompt = StyleDim.Render("optional commit title (blank uses GitHub default)")
	}
	lines = append(lines, " "+StyleAccentBd.Render(">")+" "+TruncateText(prompt, innerW-4))
	lines = append(lines, "")

	footerParts := []string{
		RenderKeycap("Enter", "confirm "+methods[methodIdx]+" merge", true),
		RenderKeycap("Tab", "method", false),
	}
	if p.PR.IsBehind() && mergeable != "CONFLICTING" {
		footerParts = append(footerParts, RenderKeycap("U", "update branch", false))
	}
	footerParts = append(footerParts, RenderKeycap("Esc", "cancel", false))
	footer := strings.Join(footerParts, "   ")
	if busy {
		footer = StyleAccent.Render("merging pull request…")
	}
	lines = append(lines, " "+footer)

	border := ColorAccent
	if mergeable == "CONFLICTING" || baseFailing {
		border = ColorBad
	} else if p.PR.IsBehind() || (p.HasChecks && p.Checks.State == "failure") {
		border = ColorWarn
	}
	panel := RenderPanel(fmt.Sprintf("merge #%d", p.PR.Number), "", "esc cancels", ColorDim, modalW, modalH, true, border, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderUpdateBranchModal renders the centered confirmation modal for updating a PR branch from base ([U]).
func RenderUpdateBranchModal(bg string, p github.PRPipeline, baseBuild *github.Build, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 82)
	modalH := clampInt(termH-6, 12, 16)
	innerW := modalW - 2

	shortHead := p.PR.HeadSHA
	if len(shortHead) > 7 {
		shortHead = shortHead[:7]
	}
	stateLbl := p.PR.MergeStateStatus
	if stateLbl == "" {
		stateLbl = "UNKNOWN"
	}

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title), innerW-2)))
	lines = append(lines, StyleDim.Render(TruncateText(fmt.Sprintf(" %s ← %s · head: %s · state: %s", p.PR.HeadRef, p.PR.BaseRef, shortHead, stateLbl), innerW-1)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	baseFailing := baseBuild != nil && (baseBuild.State == "failure" || baseBuild.Failing)
	conflicting := p.PR.Mergeable == "CONFLICTING"
	if conflicting {
		lines = append(lines, StyleBadBd.Render(TruncateText(" ⚠ PR has merge conflicts — remote update-branch will be rejected", innerW-1)))
		lines = append(lines, StyleDim.Render(TruncateText("   Press [X] to resolve conflicts locally in an isolated worktree.", innerW-1)))
	} else {
		lines = append(lines, StyleText.Render(TruncateText(fmt.Sprintf(" Merges origin/%s into %s on GitHub and triggers fresh CI checks.", p.PR.BaseRef, p.PR.HeadRef), innerW-1)))
		if baseFailing {
			lines = append(lines, StyleBadBd.Render(TruncateText(fmt.Sprintf(" ⚠ base branch %s (%s) is failing — updated PR checks may fail too", p.PR.BaseRef, baseBuild.SHA), innerW-1)))
		} else if p.PR.IsBehind() {
			lines = append(lines, StyleAccent.Render(TruncateText(fmt.Sprintf(" • branch is behind %s; updating validates against latest base", p.PR.BaseRef), innerW-1)))
		} else {
			lines = append(lines, StyleDim.Render(TruncateText(" • branch is not marked behind; GitHub will fast-forward if newer", innerW-1)))
		}
	}
	lines = append(lines, "")

	var footer string
	if conflicting {
		footer = RenderKeycap("X", "resolve conflicts", true) + "   " + RenderKeycap("Esc/n", "cancel", false)
	} else {
		footer = RenderKeycap("Enter/y", "confirm update branch", true) + "   " + RenderKeycap("Esc/n", "cancel", false)
	}
	if busy {
		footer = StyleAccent.Render("updating PR branch from base…")
	}
	lines = append(lines, " "+footer)

	border := ColorAccent
	if conflicting || baseFailing {
		border = ColorBad
	} else if p.PR.IsBehind() {
		border = ColorWarn
	}
	panel := RenderPanel(fmt.Sprintf("update #%d", p.PR.Number), "", "esc cancels", ColorDim, modalW, modalH, true, border, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderRerunModal renders the centered confirmation modal for rerunning workflows ([R]).
func RenderRerunModal(bg string, view app.ViewMode, pr *github.PRPipeline, prStage string, scope app.RerunScope, modeIdx int, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 80)
	modalH := clampInt(termH-6, 14, 18)
	innerW := modalW - 2

	modeIdx = clampInt(modeIdx, 0, 1)
	if !scope.CanRerunFailed() {
		modeIdx = 1
	}

	b := scope.Build
	heading := fmt.Sprintf(" %s · %s (%s)", b.Title, b.Branch, b.SHA)
	title := "rerun · " + b.SHA
	contextLine := fmt.Sprintf(" view: runs · state: %s · %d workflow(s)", b.State, len(b.Runs))
	if view == app.ViewPRs && pr != nil {
		stageLbl := "PR Checks"
		if prStage == github.StagePostMerge {
			stageLbl = "Post-Merge"
		}
		title = fmt.Sprintf("rerun #%d", pr.PR.Number)
		heading = fmt.Sprintf(" #%d %s", pr.PR.Number, pr.PR.Title)
		contextLine = fmt.Sprintf(" stage: %s · %s (%s) · state: %s", stageLbl, b.Branch, b.SHA, b.State)
	}

	targets := scope.AllRuns
	if modeIdx == 0 && scope.CanRerunFailed() {
		targets = scope.FailedRuns
	}
	var wfNames []string
	for _, r := range targets {
		lbl := r.Workflow
		if lbl == "" {
			lbl = fmt.Sprintf("run#%d", r.ID)
		}
		wfNames = append(wfNames, fmt.Sprintf("%s (%s)", lbl, r.State))
	}

	var lines []string
	lines = append(lines, StyleBold.Render(TruncateText(heading, innerW-1)))
	lines = append(lines, StyleDim.Render(TruncateText(contextLine, innerW-1)))
	lines = append(lines, StyleInfo.Render(TruncateText(" targets: "+strings.Join(wfNames, ", "), innerW-1)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	modes := []struct {
		label   string
		desc    string
		enabled bool
	}{
		{"Rerun failed jobs", "retry failed/cancelled jobs only", scope.CanRerunFailed()},
		{"Rerun all jobs", "re-execute entire workflow run(s)", scope.CanRerunAny()},
	}
	for i, m := range modes {
		radio := "○"
		lbl := StyleDim.Render(m.label)
		if !m.enabled {
			lbl = StyleDim.Render(m.label + " (no failed runs)")
		} else if i == modeIdx {
			radio = StyleAccentBd.Render("●")
			lbl = StyleAccentBd.Render(m.label)
		}
		lines = append(lines, TruncateText(fmt.Sprintf(" [%d] %s %s  %s", i+1, radio, lbl, StyleDim.Render(m.desc)), innerW-1))
	}
	lines = append(lines, "")

	actionLbl := "confirm rerun all jobs"
	if modeIdx == 0 && scope.CanRerunFailed() {
		actionLbl = "confirm rerun failed jobs"
	}
	footer := RenderKeycap("Enter/y", actionLbl, true) + "   " +
		RenderKeycap("Tab", "switch mode", false) + "   " +
		RenderKeycap("Esc/n", "cancel", false)
	if busy {
		footer = StyleAccent.Render("triggering workflow rerun…")
	}
	lines = append(lines, " "+footer)

	border := ColorAccent
	if scope.CanRerunFailed() {
		border = ColorWarn
	}
	panel := RenderPanel(title, "", "esc cancels", ColorDim, modalW, modalH, true, border, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderConversationCommentModal renders the centered modal for posting a PR-level Conversation comment ([i]).
func RenderConversationCommentModal(bg string, p github.PRPipeline, body string, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 80)
	modalH := clampInt(termH-6, 12, 15)
	innerW := modalW - 2

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title), innerW-2)))
	lines = append(lines, StyleDim.Render(TruncateText(fmt.Sprintf(" %s → %s · posts a conversation comment on GitHub", p.PR.HeadRef, p.PR.BaseRef), innerW-1)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	prompt := body + StyleAccentBd.Render("█")
	if body == "" {
		prompt = StyleDim.Render("write a comment on this pull request…")
	}
	lines = append(lines, " "+StyleAccentBd.Render(">")+" "+TruncateText(prompt, innerW-4))
	lines = append(lines, "")

	footer := RenderKeycap("Enter", "post comment", true) + "   " +
		RenderKeycap("Ctrl+E", "editor", false) + "   " +
		RenderKeycap("Esc", "cancel", false)
	if busy {
		footer = StyleAccent.Render("posting comment…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel(fmt.Sprintf("comment #%d", p.PR.Number), "", "esc cancels", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderDraftModal renders the centered confirmation modal for toggling PR Draft <-> Ready ([D]).
func RenderDraftModal(bg string, p github.PRPipeline, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 78)
	modalH := clampInt(termH-6, 11, 14)
	innerW := modalW - 2

	toDraft := !p.PR.Draft
	title := fmt.Sprintf("ready #%d", p.PR.Number)
	desc := "Marks this draft pull request as ready for review and notifies reviewers."
	actionLbl := "confirm ready for review"
	if toDraft {
		title = fmt.Sprintf("draft #%d", p.PR.Number)
		desc = "Converts this pull request back to draft (prevents merging until marked ready)."
		actionLbl = "confirm convert to draft"
	}

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title), innerW-2)))
	lines = append(lines, StyleDim.Render(TruncateText(fmt.Sprintf(" %s → %s · author: %s", p.PR.HeadRef, p.PR.BaseRef, p.PR.Author), innerW-1)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))
	lines = append(lines, " "+StyleText.Render(TruncateText(desc, innerW-2)))
	lines = append(lines, "")

	footer := RenderKeycap("Enter/y", actionLbl, true) + "   " + RenderKeycap("Esc/n", "cancel", false)
	if busy {
		footer = StyleAccent.Render("updating pull request draft state…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel(title, "", "esc cancels", ColorDim, modalW, modalH, true, ColorWarn, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}
