package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// PRTab selects the active sub-tab in the prs detail workspace.
type PRTab string

const (
	PRTabConversation PRTab = "conversation"
	PRTabCommits      PRTab = "commits"
	PRTabFiles        PRTab = "files"
)

func (m *Model) renderPRPanelWithTabs(rect Rect, p github.PRPipeline, detail github.PRDetail, hasDetail bool, focused bool, hits *[]Hitbox, body string) string {
	convCount := 0
	commitCount := 0
	if hasDetail {
		for _, it := range detail.Timeline {
			if it.Kind == github.TimelineComment || it.Kind == github.TimelineReview {
				convCount++
			}
		}
		commitCount = len(detail.Commits)
	}
	filesCount := p.PR.ChangedFiles
	if files, ok := m.ctrl.PRFiles(p.PR.Number); ok && len(files) > 0 {
		filesCount = len(files)
	}

	borderColor := ColorDim
	if focused {
		borderColor = ColorAccent
	}
	bStyle := lipgloss.NewStyle().Foreground(borderColor)

	diffStat := ""
	if p.PR.ChangedFiles > 0 || p.PR.Additions > 0 || p.PR.Deletions > 0 {
		diffStat = StyleOK.Render(fmt.Sprintf("+%d", p.PR.Additions)) + " " + StyleBad.Render(fmt.Sprintf("-%d", p.PR.Deletions))
	}
	tabHint := StyleAccentBd.Render("[ / ]") + " " + StyleDim.Render("tab")
	rightContent := tabHint
	if diffStat != "" {
		rightContent = diffStat + bStyle.Render(" ─ ") + tabHint
	}
	innerW := max(2, rect.W-2)
	rightLabel := bStyle.Render(" ") + rightContent + bStyle.Render("─")
	if lipgloss.Width(rightLabel) > innerW/2 {
		if diffStat != "" {
			rightLabel = bStyle.Render(" ") + diffStat + bStyle.Render("─")
		} else {
			rightLabel = ""
		}
	}
	maxLeftX := rect.X + 1 + max(0, innerW-lipgloss.Width(rightLabel))

	tabs := []struct {
		id    PRTab
		label string
	}{
		{PRTabConversation, fmt.Sprintf("Conversation %d", convCount)},
		{PRTabCommits, fmt.Sprintf("Commits %d", commitCount)},
		{PRTabFiles, fmt.Sprintf("Files changed %d", filesCount)},
	}

	var leftBuf strings.Builder
	leftBuf.WriteString(bStyle.Render("─ "))
	cx := rect.X + 3
	for i, t := range tabs {
		if i > 0 {
			sep := bStyle.Render(" ─ ")
			leftBuf.WriteString(sep)
			cx += lipgloss.Width(sep)
		}
		active := m.prTab == t.id
		pill := StyleDim.Render(t.label)
		if active {
			if focused {
				pill = StyleAccentBd.Render("▸ " + t.label)
			} else {
				pill = StyleBold.Render("▸ " + t.label)
			}
		}
		w := lipgloss.Width(pill)
		if cx+w <= maxLeftX {
			*hits = append(*hits, Hitbox{
				Rect:   Rect{X: cx, Y: rect.Y, W: w, H: 1},
				Action: HitSelectPRTab,
				StrVal: string(t.id),
			})
		}
		leftBuf.WriteString(pill)
		cx += w
	}
	leftBuf.WriteString(bStyle.Render(" "))

	return renderBoxedPanel(leftBuf.String(), rightLabel, rect.W, rect.H, focused, borderColor, body)
}

func formatRoleBadge(assoc string) string {
	switch assoc {
	case "OWNER", "MEMBER", "COLLABORATOR", "CONTRIBUTOR":
		return strings.ToLower(assoc)
	default:
		return ""
	}
}

type convCardTarget struct {
	Offset    int
	Kind      string // "pr", "issue", "review"
	SubjectID string
	Title     string
	Body      string
	CanEdit   bool
	CanDelete bool
	CanReact  bool
	Reactions []github.Reaction
}

func (m *Model) renderPRConversationPanel(rect Rect, p github.PRPipeline, detail github.PRDetail, hasDetail bool, showInlineMeta bool, hits *[]Hitbox) string {
	innerW := max(12, rect.W-2)
	innerH := max(3, rect.H-2)
	c := m.ctrl
	now := time.Now()

	type actionBtn struct {
		text   string
		action HitAction
	}
	var actions []actionBtn
	if p.PR.State == "open" && !p.PR.Merged {
		actions = append(actions, actionBtn{RenderKeycap("i", "comment", false), HitOpenConvComment})
		draftLbl := "ready"
		if !p.PR.Draft {
			draftLbl = "draft"
		}
		actions = append(actions, actionBtn{RenderKeycap("D", draftLbl, false), HitOpenDraftModal})
		if m.tall {
			if p.PR.Mergeable == "CONFLICTING" {
				actions = append(actions, actionBtn{RenderKeycap("X", "resolve", false), HitOpenConflictModal})
			} else if p.PR.IsBehind() {
				actions = append(actions, actionBtn{RenderKeycap("U", "update", false), HitOpenUpdateBranchModal})
			}
			actions = append(actions,
				actionBtn{RenderKeycap("A", "review", false), HitOpenReviewModal},
				actionBtn{RenderKeycap("M", "merge", p.PR.Mergeable != "CONFLICTING"), HitOpenMergeModal},
			)
		}
	}
	tallLbl := "full view"
	if m.tall {
		tallLbl = "show pr"
	}
	actions = append(actions,
		actionBtn{RenderKeycap("z", tallLbl, false), HitToggleTall},
		actionBtn{RenderKeycap("c", "copy link", false), HitCopyLink},
		actionBtn{RenderKeycap("o", "github", false), HitOpenGitHub},
	)

	var barBuf strings.Builder
	bx := rect.X + 1
	for _, it := range actions {
		w := lipgloss.Width(it.text)
		if bx-rect.X-1+w > innerW && bx > rect.X+1 {
			break
		}
		*hits = append(*hits, Hitbox{Rect: Rect{X: bx, Y: rect.Y + 1, W: w, H: 1}, Action: it.action})
		barBuf.WriteString(it.text)
		barBuf.WriteByte(' ')
		bx += w + 1
	}

	var rows []string
	var blockOffsets []int
	var convCards []convCardTarget
	textW := max(12, innerW-3)

	if showInlineMeta && hasDetail {
		var metaChips []string
		if len(detail.Reviewers) > 0 {
			var rvs []string
			for _, rv := range detail.Reviewers {
				rvs = append(rvs, reviewerGlyph(rv)+rv.Login)
			}
			metaChips = append(metaChips, "reviewers: "+strings.Join(rvs, ", "))
		}
		if len(detail.Labels) > 0 {
			var lbs []string
			for _, lb := range detail.Labels {
				lbs = append(lbs, lb.Name)
			}
			metaChips = append(metaChips, "labels: "+strings.Join(lbs, ", "))
		}
		if detail.Milestone != "" {
			metaChips = append(metaChips, "milestone: "+detail.Milestone)
		}
		if len(detail.LinkedIssues) > 0 {
			var issNums []string
			for _, iss := range detail.LinkedIssues {
				issNums = append(issNums, fmt.Sprintf("#%d", iss.Number))
			}
			metaChips = append(metaChips, "closes: "+strings.Join(issNums, ", "))
		}
		if len(metaChips) > 0 {
			rows = append(rows, " "+StyleDim.Render(TruncateText(strings.Join(metaChips, " · "), innerW-2)))
			rows = append(rows, StyleDim.Render(strings.Repeat("─", innerW)))
		}
	}

	// PR Description card
	descIdx := len(convCards)
	descOffset := len(rows)
	blockOffsets = append(blockOffsets, descOffset)
	if hasDetail {
		convCards = append(convCards, convCardTarget{
			Offset:    descOffset,
			Kind:      "pr",
			SubjectID: detail.NodeID,
			Title:     fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title),
			Body:      p.PR.Body,
			CanReact:  detail.ViewerCanReact || detail.NodeID != "",
			Reactions: detail.BodyReactions,
		})
	}
	roleStr := ""
	if hasDetail {
		if role := formatRoleBadge(detail.AuthorAssociation); role != "" {
			roleStr = " [" + role + "]"
		}
	}
	descLead := " "
	if m.convCardIdx == descIdx && m.focusPanel == "log" && hasDetail {
		descLead = StyleAccentBd.Render("▎")
	}
	descHdr := fmt.Sprintf(" @%s%s · %s → %s · updated %s", p.PR.Author, roleStr, p.PR.HeadRef, p.PR.BaseRef, FormatAgo(p.PR.UpdatedAt, now))
	rows = append(rows,
		descLead+StyleBold.Render(TruncateText(p.PR.Title, innerW-2)),
		StyleInfo.Render(TruncateText(descHdr, innerW-1)),
		StyleDim.Render(strings.Repeat("─", innerW)),
	)
	body := strings.TrimSpace(p.PR.Body)
	if body == "" {
		rows = append(rows, " "+StyleDim.Render("(no description provided)"))
	} else {
		for _, seg := range RenderMarkdown(body, textW) {
			rows = append(rows, " "+seg)
		}
	}
	if hasDetail {
		if rLine := formatReactionsLine(detail.BodyReactions); rLine != "" {
			rows = append(rows, " "+rLine)
		}
	}

	// Timeline events
	switch {
	case !hasDetail && c.PRDetailLoading:
		rows = append(rows, "", " "+StyleDim.Render("loading conversation timeline…"))
	case !hasDetail && c.PRDetailError != "":
		rows = append(rows, "", " "+StyleBad.Render(TruncateText(c.PRDetailError, innerW-2)))
	case hasDetail && len(detail.Timeline) > 0:
		rows = append(rows, "", StyleDim.Render(strings.Repeat("─", innerW)))
		for _, it := range detail.Timeline {
			ago := FormatAgo(it.CreatedAt, now)
			switch it.Kind {
			case github.TimelineComment:
				cIdx := len(convCards)
				cOff := len(rows)
				blockOffsets = append(blockOffsets, cOff)
				convCards = append(convCards, convCardTarget{
					Offset:    cOff,
					Kind:      "issue",
					SubjectID: it.ID,
					Title:     fmt.Sprintf("comment by @%s", it.Actor),
					Body:      it.Body,
					CanEdit:   it.ViewerCanUpdate || (it.ViewerDidAuthor && it.ID != ""),
					CanDelete: it.ViewerCanDelete || (it.ViewerDidAuthor && it.ID != ""),
					CanReact:  it.ViewerCanReact || it.ID != "",
					Reactions: it.Reactions,
				})
				barStyle := StyleInfo
				if m.convCardIdx == cIdx && m.focusPanel == "log" {
					barStyle = StyleAccentBd
				}
				rBadge := ""
				if role := formatRoleBadge(it.ActorRole); role != "" {
					rBadge = " [" + role + "]"
				}
				hdr := fmt.Sprintf("💬 @%s%s · %s", it.Actor, rBadge, ago)
				rows = append(rows, barStyle.Render("▎")+" "+barStyle.Bold(true).Render(TruncateText(hdr, innerW-3)))
				for _, seg := range RenderMarkdown(it.Body, max(10, textW-2)) {
					rows = append(rows, barStyle.Render("▎")+" "+seg)
				}
				if rLine := formatReactionsLine(it.Reactions); rLine != "" {
					rows = append(rows, barStyle.Render("▎")+" "+rLine)
				}
				rows = append(rows, "")
			case github.TimelineReview:
				cIdx := len(convCards)
				cOff := len(rows)
				blockOffsets = append(blockOffsets, cOff)
				convCards = append(convCards, convCardTarget{
					Offset:    cOff,
					Kind:      "review",
					SubjectID: it.ID,
					Title:     fmt.Sprintf("review by @%s", it.Actor),
					Body:      it.Body,
					CanEdit:   it.ViewerCanUpdate || (it.ViewerDidAuthor && it.ID != ""),
					CanReact:  it.ViewerCanReact || it.ID != "",
					Reactions: it.Reactions,
				})
				glyph, stLbl, stStyle := reviewStateDisplay(it.State)
				barStyle := stStyle
				if m.convCardIdx == cIdx && m.focusPanel == "log" {
					barStyle = StyleAccentBd
				}
				hdr := fmt.Sprintf("%s @%s %s · %s", glyph, it.Actor, stLbl, ago)
				rows = append(rows, barStyle.Render("▎")+" "+stStyle.Bold(true).Render(TruncateText(hdr, innerW-3)))
				if strings.TrimSpace(it.Body) != "" {
					for _, seg := range RenderMarkdown(it.Body, max(10, textW-2)) {
						rows = append(rows, barStyle.Render("▎")+" "+seg)
					}
				}
				for _, rc := range it.Comments {
					lineLbl := fmt.Sprintf("%s:L%d", rc.Path, rc.Line)
					snippet := strings.ReplaceAll(strings.TrimSpace(rc.Body), "\n", " ")
					rows = append(rows, barStyle.Render("▎")+" "+StyleDim.Render("↳ ")+StyleAccent.Render(TruncateText(lineLbl, max(10, innerW/2)))+" "+StyleText.Render(TruncateText(snippet, max(10, innerW-len(lineLbl)-8))))
				}
				if rLine := formatReactionsLine(it.Reactions); rLine != "" {
					rows = append(rows, barStyle.Render("▎")+" "+rLine)
				}
				rows = append(rows, "")
			case github.TimelineCommit:
				icon := StatusIcon(it.State, m.spinner)
				if it.State == "" {
					icon = StyleDim.Render("○")
				}
				line := fmt.Sprintf("  %s %s %s", icon, StyleAccent.Render(it.CommitSHA), TruncateText(it.CommitMsg, max(8, innerW-18)))
				rows = append(rows, line)
			case github.TimelineLabeled:
				rows = append(rows, "  "+StyleDim.Render(fmt.Sprintf("🏷 @%s added label %s · %s", it.Actor, it.LabelName, ago)))
			case github.TimelineReviewRequested:
				rows = append(rows, "  "+StyleDim.Render(fmt.Sprintf("👁 @%s requested review from @%s · %s", it.Actor, it.TargetLogin, ago)))
			case github.TimelineReadyForReview:
				rows = append(rows, "  "+StyleOK.Render(fmt.Sprintf("● @%s marked ready for review · %s", it.Actor, ago)))
			case github.TimelineConvertedToDraft:
				rows = append(rows, "  "+StyleDim.Render(fmt.Sprintf("○ @%s converted to draft · %s", it.Actor, ago)))
			case github.TimelineMerged:
				rows = append(rows, "  "+StyleOK.Bold(true).Render(fmt.Sprintf("⎇ @%s merged commit %s · %s", it.Actor, it.CommitSHA, ago)))
			case github.TimelineClosed:
				rows = append(rows, "  "+StyleBad.Render(fmt.Sprintf("✕ @%s closed this pull request · %s", it.Actor, ago)))
			case github.TimelineReopened:
				rows = append(rows, "  "+StyleOK.Render(fmt.Sprintf("↺ @%s reopened this pull request · %s", it.Actor, ago)))
			}
		}
	}

	// Pending Review banner (when viewer has an unsubmitted native GitHub pending review)
	pendingCount := c.PendingReviewCount(p.PR.Number)
	if (hasDetail && detail.PendingReview != nil) || pendingCount > 0 {
		rows = append(rows, StyleAccent.Render("▎")+" "+StyleAccentBd.Render(fmt.Sprintf("⏳ Pending review (%d comment(s)) — press [A] to submit or discard", pendingCount)))
		rows = append(rows, "")
	}

	// Bottom Checks & Merge Readiness Card (like GitHub's Conversation footer box)
	blockOffsets = append(blockOffsets, len(rows))
	rows = append(rows, StyleDim.Render(strings.Repeat("─", innerW)))
	rows = append(rows, m.renderConversationReadinessBox(p, innerW)...)

	viewH := max(1, innerH-1)
	m.convBlockOffsets = blockOffsets
	m.convCards = convCards
	m.lastConvRows = len(rows)
	m.lastConvViewH = viewH
	m.convScroll = clampInt(m.convScroll, 0, max(0, len(rows)-viewH))

	endRow := min(len(rows), m.convScroll+viewH)
	visible := make([]string, 0, 1+(endRow-m.convScroll))
	visible = append(visible, barBuf.String())
	visible = append(visible, rows[m.convScroll:endRow]...)

	*hits = append(*hits, Hitbox{Rect: rect, Action: HitFocusPanel, StrVal: "log"})
	return m.renderPRPanelWithTabs(rect, p, detail, hasDetail, m.focusPanel == "log", hits, strings.Join(visible, "\n"))
}

func (m *Model) renderConversationReadinessBox(p github.PRPipeline, width int) []string {
	var checksLine string
	switch {
	case p.WaitingPostMerge:
		checksLine = StatusIcon("running", m.spinner) + " " + StyleAccent.Render("Waiting for post-merge workflows… ([v] runs)")
	case p.HasPostMerge:
		st := p.PostMerge.State
		if p.PostMerge.Failing {
			st = "failure"
		}
		checksLine = StatusIcon(st, m.spinner) + " " + StyleBold.Render(fmt.Sprintf("Post-merge %s", st)) + StyleDim.Render(fmt.Sprintf(" (%d workflows · [v] runs)", len(p.PostMerge.Runs)))
	case p.HasChecks:
		st := p.Checks.State
		if p.Checks.Failing {
			st = "failure"
		}
		lbl := "Checks " + st
		if st == "success" {
			lbl = "All checks have passed"
		}
		checksLine = StatusIcon(st, m.spinner) + " " + StyleBold.Render(lbl) + StyleDim.Render(fmt.Sprintf(" (%d workflows · [v] runs)", len(p.Checks.Runs)))
	default:
		checksLine = StyleDim.Render("○ No checks reported yet")
	}

	var mergeLine string
	switch {
	case p.PR.Merged:
		mergeLine = StyleOK.Render(fmt.Sprintf("⎇ Pull request merged into %s", p.PR.BaseRef))
	case p.PR.State == "closed":
		mergeLine = StyleDim.Render("✕ Pull request is closed")
	case p.PR.Mergeable == "CONFLICTING":
		mergeLine = StyleBadBd.Render("⚠ Branch has conflicts that must be resolved ([X] resolve)")
	case p.PR.Draft:
		mergeLine = StyleDim.Render("○ Still in draft — press [D] to mark ready for review")
	case p.PR.ReviewDecision == "CHANGES_REQUESTED":
		mergeLine = StyleBad.Render("! Changes requested by reviewer ([A] review)")
	case p.PR.IsBehind():
		mergeLine = StyleWarn.Render(fmt.Sprintf("⇣ Branch is behind %s ([U] update branch)", p.PR.BaseRef))
	default:
		mergeLine = StyleOK.Render("✓ Ready to merge ([M] merge)")
	}

	return []string{
		" " + TruncateText(checksLine, max(10, width-2)),
		" " + TruncateText(mergeLine, max(10, width-2)),
	}
}

func reviewStateDisplay(state string) (glyph, label string, style lipgloss.Style) {
	switch state {
	case "APPROVED":
		return "✓", "approved", StyleOK
	case "CHANGES_REQUESTED":
		return "!", "requested changes", StyleBad
	case "DISMISSED":
		return "–", "dismissed review", StyleDim
	default:
		return "💬", "reviewed", StyleInfo
	}
}

func reviewerGlyph(rv github.PRReviewer) string {
	switch rv.State {
	case "APPROVED":
		return StyleOK.Render("✓ ")
	case "CHANGES_REQUESTED":
		return StyleBad.Render("! ")
	case "COMMENTED":
		return StyleInfo.Render("💬 ")
	default:
		return StyleDim.Render("○ ")
	}
}

func (m *Model) renderPRCommitsPanel(rect Rect, p github.PRPipeline, detail github.PRDetail, hasDetail bool, hits *[]Hitbox) string {
	innerW := max(12, rect.W-2)
	innerH := max(3, rect.H-2)
	c := m.ctrl
	now := time.Now()

	type actionBtn struct {
		text   string
		action HitAction
	}
	actions := []actionBtn{
		{RenderKeycap("v", "view runs", true), HitToggleView},
	}
	tallLbl := "full view"
	if m.tall {
		tallLbl = "show pr"
	}
	actions = append(actions,
		actionBtn{RenderKeycap("z", tallLbl, false), HitToggleTall},
		actionBtn{RenderKeycap("o", "github", false), HitOpenGitHub},
	)

	var barBuf strings.Builder
	bx := rect.X + 1
	for _, it := range actions {
		w := lipgloss.Width(it.text)
		if bx-rect.X-1+w > innerW && bx > rect.X+1 {
			break
		}
		hb := Hitbox{Rect: Rect{X: bx, Y: rect.Y + 1, W: w, H: 1}, Action: it.action}
		if it.action == HitSelectPRTab {
			hb.StrVal = string(PRTabFiles)
		}
		*hits = append(*hits, hb)
		barBuf.WriteString(it.text)
		barBuf.WriteByte(' ')
		bx += w + 1
	}

	viewH := max(1, innerH-1)
	var rows []string

	switch {
	case !hasDetail && c.PRDetailLoading:
		rows = append(rows, "", " "+StyleDim.Render("loading commits…"))
	case !hasDetail && c.PRDetailError != "":
		rows = append(rows, "", " "+StyleBad.Render(TruncateText(c.PRDetailError, innerW-2)))
	case len(detail.Commits) == 0:
		rows = append(rows, "", " "+StyleDim.Render("no commits found"))
	default:
		m.commitIdx = clampInt(m.commitIdx, 0, len(detail.Commits)-1)
		if m.commitIdx < m.commitsScroll {
			m.commitsScroll = m.commitIdx
		} else if m.commitIdx >= m.commitsScroll+viewH {
			m.commitsScroll = m.commitIdx - viewH + 1
		}
		m.commitsScroll = clampInt(m.commitsScroll, 0, max(0, len(detail.Commits)-viewH))

		end := min(len(detail.Commits), m.commitsScroll+viewH)
		for idx := m.commitsScroll; idx < end; idx++ {
			cm := detail.Commits[idx]
			current := idx == m.commitIdx
			marker := " "
			if current {
				marker = StyleAccentBd.Render("▎")
			}
			icon := StyleDim.Render("○")
			if cm.CheckState != "" {
				icon = StatusIcon(cm.CheckState, m.spinner)
			}
			sha := StyleAccent.Render(cm.ShortSHA)
			rightMeta := StyleDim.Render(cm.Author + " · " + FormatAgo(cm.CommittedAt, now))
			msgMax := max(8, innerW-lipgloss.Width(rightMeta)-14)
			msg := TruncateText(cm.Message, msgMax)
			if current {
				msg = StyleBold.Render(msg)
			}
			left := marker + icon + " " + sha + "  " + msg
			gap := max(1, innerW-lipgloss.Width(left)-lipgloss.Width(rightMeta))
			rows = append(rows, left+strings.Repeat(" ", gap)+rightMeta)
			*hits = append(*hits, Hitbox{
				Rect:   Rect{X: rect.X + 1, Y: rect.Y + 1 + len(rows), W: innerW, H: 1},
				Action: HitSelectPRCommit,
				IntVal: int64(idx),
			})
		}
	}

	visible := append([]string{barBuf.String()}, rows...)
	*hits = append(*hits, Hitbox{Rect: rect, Action: HitFocusPanel, StrVal: "log"})
	return m.renderPRPanelWithTabs(rect, p, detail, hasDetail, m.focusPanel == "log", hits, strings.Join(visible, "\n"))
}
