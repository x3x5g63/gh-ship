package tui

import (
	"fmt"
	"strings"

	"github.com/x3x5g63/gh-ship/internal/github"
	"github.com/x3x5g63/gh-ship/internal/gitworktree"
)

// ConflictModalState holds UI state for the isolated worktree conflict resolver modal ([X]).
type ConflictModalState struct {
	StrategyIdx int // 0 = merge, 1 = rebase
	FileIdx     int
	BlockIdx    int
	ConfirmPush bool
}

// RenderConflictModal renders the centered modal for preparing, resolving, and pushing PR conflicts.
func RenderConflictModal(
	bg string,
	p github.PRPipeline,
	sess *gitworktree.Session,
	st ConflictModalState,
	busy bool,
	errMsg string,
	termW, termH int,
) (string, Rect) {
	if sess == nil {
		return renderConflictSetupModal(bg, p, st.StrategyIdx, busy, errMsg, termW, termH)
	}
	if st.ConfirmPush {
		return renderConflictPushConfirmModal(bg, p, sess, busy, errMsg, termW, termH)
	}
	return renderConflictEditorModal(bg, p, sess, st, busy, errMsg, termW, termH)
}

func renderConflictSetupModal(bg string, p github.PRPipeline, strategyIdx int, busy bool, errMsg string, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 54, 82)
	modalH := clampInt(termH-6, 15, 19)
	innerW := modalW - 2

	strategyIdx = clampInt(strategyIdx, 0, 1)
	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title), innerW-2)))
	lines = append(lines, StyleDim.Render(TruncateText(fmt.Sprintf(" %s → %s · worktree runs isolated from your checkout", p.PR.HeadRef, p.PR.BaseRef), innerW-1)))

	if p.PR.IsCrossRepo {
		target := p.PR.HeadRepo
		if target == "" {
			target = p.PR.Author + " fork"
		}
		if !p.PR.MaintainerCanModify {
			lines = append(lines, StyleWarn.Render(TruncateText(" ⚠ fork PR (maintainer_can_modify=false): push may require fork write access", innerW-1)))
		} else {
			lines = append(lines, StyleInfo.Render(TruncateText(" fork PR: resolved commit will push to "+target+" ("+p.PR.HeadRef+")", innerW-1)))
		}
	}
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	strategies := []struct {
		label string
		desc  string
	}{
		{"Merge origin/" + p.PR.BaseRef, "keeps history, regular git push (recommended)"},
		{"Rebase origin/" + p.PR.BaseRef, "linear history, push --force-with-lease"},
	}
	for i, s := range strategies {
		radio := "○"
		lbl := StyleDim.Render(s.label)
		if i == strategyIdx {
			radio = StyleAccentBd.Render("●")
			lbl = StyleAccentBd.Render(s.label)
		}
		line := fmt.Sprintf(" [%d] %s %s  %s", i+1, radio, lbl, StyleDim.Render(s.desc))
		lines = append(lines, TruncateText(line, innerW-1))
	}

	if errMsg != "" {
		lines = append(lines, "")
		lines = append(lines, " "+StyleBadBd.Render(TruncateText(errMsg, innerW-2)))
	} else {
		lines = append(lines, "")
		lines = append(lines, " "+StyleDim.Render("Creates a temporary git worktree in /tmp; cleans up automatically on cancel/push."))
	}
	lines = append(lines, "")

	footer := RenderKeycap("Enter", "prepare worktree", true) + "   " +
		RenderKeycap("Tab", "switch merge/rebase", false) + "   " +
		RenderKeycap("Esc", "cancel", false)
	if busy {
		footer = StyleAccent.Render("fetching refs & preparing isolated worktree…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel(fmt.Sprintf("resolve conflicts #%d", p.PR.Number), "", "esc cancels", ColorDim, modalW, modalH, true, ColorBad, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

func renderConflictEditorModal(
	bg string,
	p github.PRPipeline,
	sess *gitworktree.Session,
	st ConflictModalState,
	busy bool,
	errMsg string,
	termW, termH int,
) (string, Rect) {
	modalW := clampInt(termW-6, 66, 108)
	modalH := clampInt(termH-4, 20, 32)
	innerW := modalW - 2

	rem := sess.RemainingCount()
	statusTag := StyleBad.Render(fmt.Sprintf("%d remaining", rem))
	if rem == 0 {
		statusTag = StyleOK.Bold(true).Render("all files resolved — ready to push")
	}

	var lines []string
	head := fmt.Sprintf(" #%d %s · strategy: %s · %s", p.PR.Number, sess.HeadRef, sess.Strategy, statusTag)
	lines = append(lines, TruncateText(head, innerW-1))
	if sess.Notice != "" {
		lines = append(lines, " "+StyleInfo.Render(TruncateText(sess.Notice, innerW-2)))
	}
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	// Show file selector row(s).
	fileIdx := clampInt(st.FileIdx, 0, max(0, len(sess.Files)-1))
	maxListRows := clampInt(len(sess.Files), 1, 5)
	if len(sess.Files) == 0 {
		lines = append(lines, " "+StyleOK.Render("✓ No conflicts found in worktree — ready to commit/push."))
	} else {
		startF := 0
		if fileIdx >= maxListRows {
			startF = fileIdx - maxListRows + 1
		}
		endF := min(len(sess.Files), startF+maxListRows)
		for i := startF; i < endF; i++ {
			cf := sess.Files[i]
			marker := " "
			if i == fileIdx {
				marker = StyleAccentBd.Render("▎")
			}
			glyph := StyleBad.Render("✗")
			detail := fmt.Sprintf("(%d block)", len(cf.Blocks))
			if len(cf.Blocks) != 1 {
				detail = fmt.Sprintf("(%d blocks)", len(cf.Blocks))
			}
			if cf.Binary {
				detail = "(binary)"
			} else if len(cf.Blocks) == 0 && !cf.Resolved {
				detail = fmt.Sprintf("(%s)", cf.StatusCode)
			}
			if cf.Resolved {
				glyph = StyleOK.Render("✓")
				detail = "(resolved & staged)"
			}
			nameStyle := StyleText
			if i == fileIdx {
				nameStyle = StyleBold
			}
			row := marker + glyph + " " + nameStyle.Render(cf.Path) + " " + StyleDim.Render(detail)
			lines = append(lines, TruncateText(row, innerW-1))
		}
	}
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	// Conflict block preview area.
	fixedLines := len(lines) + 3 // 2 footer/error lines + padding
	previewH := max(5, modalH-2-fixedLines)
	var preview []string
	if fileIdx >= 0 && fileIdx < len(sess.Files) {
		cf := sess.Files[fileIdx]
		if cf.Binary {
			preview = append(preview, StyleDim.Render(" binary file conflict — press [1] Ours or [2] Theirs via $EDITOR / git checkout"))
		} else if len(cf.Blocks) > 0 {
			bIdx := clampInt(st.BlockIdx, 0, len(cf.Blocks)-1)
			blk := cf.Blocks[bIdx]
			hdr := fmt.Sprintf(" block %d/%d (L%d–L%d) · ours=%s · theirs=%s", bIdx+1, len(cf.Blocks), blk.StartLine, blk.EndLine, blk.OursLabel, blk.TheirsLabel)
			preview = append(preview, StyleAccent.Render(TruncateText(hdr, innerW-1)))
			preview = append(preview, StyleOK.Render(" <<<<<<< OURS ("+sess.HeadRef+")"))
			for _, l := range blk.OursLines {
				preview = append(preview, StyleOK.Render(" + "+TruncateText(l, innerW-5)))
			}
			if len(blk.BaseLines) > 0 {
				preview = append(preview, StyleDim.Render(" ||||||| BASE"))
				for _, l := range blk.BaseLines {
					preview = append(preview, StyleDim.Render(" | "+TruncateText(l, innerW-5)))
				}
			}
			preview = append(preview, StyleDim.Render(" ======="))
			for _, l := range blk.TheirsLines {
				preview = append(preview, StyleInfo.Render(" - "+TruncateText(l, innerW-5)))
			}
			preview = append(preview, StyleInfo.Render(" >>>>>>> THEIRS (origin/"+sess.BaseRef+")"))
		} else {
			preview = append(preview, StyleOK.Render(" ✓ No conflict markers remaining in "+cf.Path+":"))
			for _, l := range strings.Split(strings.TrimRight(cf.Preview, "\n"), "\n") {
				preview = append(preview, "  "+StyleDim.Render(TruncateText(l, innerW-4)))
			}
		}
	}
	for len(preview) > previewH {
		preview = preview[:previewH]
	}
	for len(preview) < previewH {
		preview = append(preview, "")
	}
	lines = append(lines, preview...)

	if errMsg != "" {
		lines = append(lines, " "+StyleBadBd.Render(TruncateText(errMsg, innerW-2)))
	} else {
		lines = append(lines, "")
	}

	var acts []string
	acts = append(acts,
		RenderKeycap("1/o", "ours", false),
		RenderKeycap("2/t", "theirs", false),
		RenderKeycap("3/b", "both", false),
		RenderKeycap("e", "$EDITOR", false),
		RenderKeycap("s", "stage", false),
		RenderKeycap("P", "push…", rem == 0),
		RenderKeycap("Esc", "abort", false),
	)
	footer := " " + strings.Join(acts, "  ")
	if busy {
		footer = " " + StyleAccent.Render("updating worktree…")
	}
	lines = append(lines, TruncateText(footer, innerW-1))

	corner := fmt.Sprintf("worktree · %d files", len(sess.Files))
	border := ColorOK
	if rem > 0 {
		border = ColorBad
	}
	panel := RenderPanel(fmt.Sprintf("resolve conflicts #%d", p.PR.Number), "", corner, ColorDim, modalW, modalH, true, border, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

func renderConflictPushConfirmModal(bg string, p github.PRPipeline, sess *gitworktree.Session, busy bool, errMsg string, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 54, 82)
	modalH := clampInt(termH-6, 14, 18)
	innerW := modalW - 2

	pushCmd := fmt.Sprintf("git push %s HEAD:refs/heads/%s", sess.PushTarget, sess.HeadRef)
	if sess.Strategy == gitworktree.StrategyRebase {
		pushCmd = fmt.Sprintf("git push --force-with-lease %s HEAD:refs/heads/%s", sess.PushTarget, sess.HeadRef)
	}

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("Confirm remote push for PR #%d", p.PR.Number), innerW-2)))
	lines = append(lines, StyleDim.Render(TruncateText(fmt.Sprintf(" strategy: %s · %d file(s) staged · worktree removed after push", sess.Strategy, len(sess.Files)), innerW-1)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))
	lines = append(lines, " "+StyleAccent.Render(TruncateText(pushCmd, innerW-2)))
	if sess.IsCrossRepo {
		warn := fmt.Sprintf(" target: cross-repo fork (%s)", sess.HeadRepo)
		if !sess.MaintainerCanModify {
			warn += " · maintainer_can_modify=false!"
		}
		lines = append(lines, StyleWarn.Render(TruncateText(warn, innerW-1)))
	}
	lines = append(lines, "")
	if errMsg != "" {
		lines = append(lines, " "+StyleBadBd.Render(TruncateText(errMsg, innerW-2)))
	} else {
		lines = append(lines, " "+StyleDim.Render("This updates the remote PR branch and triggers fresh CI checks."))
	}
	lines = append(lines, "")

	footer := RenderKeycap("Enter/y", "confirm commit & push", true) + "   " +
		RenderKeycap("Esc/n", "back", false)
	if busy {
		footer = StyleAccent.Render("committing & pushing resolution…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel(fmt.Sprintf("confirm push #%d", p.PR.Number), "", "esc backs", ColorDim, modalW, modalH, true, ColorWarn, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}
