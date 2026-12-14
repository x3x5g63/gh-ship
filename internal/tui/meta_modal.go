package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// MetaPickerKind selects which PR metadata field the multi-select picker edits.
type MetaPickerKind string

const (
	MetaLabels    MetaPickerKind = "labels"
	MetaReviewers MetaPickerKind = "reviewers"
	MetaAssignees MetaPickerKind = "assignees"
)

// MetaOption represents one selectable row in the metadata multi-select picker.
type MetaOption struct {
	Key   string // label ID, reviewer login, or user ID
	Label string
	Hint  string
}

func buildMetaOptions(kind MetaPickerKind, meta github.RepoMetadata, prAuthor string) []MetaOption {
	var out []MetaOption
	switch kind {
	case MetaLabels:
		for _, lb := range meta.Labels {
			out = append(out, MetaOption{
				Key:   lb.ID,
				Label: lb.Name,
				Hint:  lb.Description,
			})
		}
	case MetaReviewers:
		for _, u := range meta.AssignableUsers {
			if strings.EqualFold(u.Login, prAuthor) {
				continue
			}
			out = append(out, MetaOption{
				Key:   u.Login,
				Label: "@" + u.Login,
				Hint:  u.Name,
			})
		}
	case MetaAssignees:
		for _, u := range meta.AssignableUsers {
			out = append(out, MetaOption{
				Key:   u.ID,
				Label: "@" + u.Login,
				Hint:  u.Name,
			})
		}
	}
	return out
}

func filterMetaOptions(opts []MetaOption, query string) []MetaOption {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return opts
	}
	var out []MetaOption
	for _, o := range opts {
		if strings.Contains(strings.ToLower(o.Label), q) || strings.Contains(strings.ToLower(o.Hint), q) {
			out = append(out, o)
		}
	}
	return out
}

// RenderMetaPickerModal renders the searchable multi-select modal for Labels, Reviewers, or Assignees.
func RenderMetaPickerModal(bg string, p github.PRPipeline, kind MetaPickerKind, opts []MetaOption, selected map[string]bool, query string, cursor int, loading bool, loadErr string, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 48, 76)
	maxRows := clampInt(termH-11, 5, 12)
	innerW := modalW - 2

	filtered := filterMetaOptions(opts, query)
	if len(filtered) > 0 {
		cursor = clampInt(cursor, 0, len(filtered)-1)
	} else {
		cursor = 0
	}

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(fmt.Sprintf("#%d %s", p.PR.Number, p.PR.Title), innerW-2)))
	prompt := query + StyleAccentBd.Render("█")
	if query == "" {
		prompt = StyleDim.Render("filter " + string(kind) + "…")
	}
	lines = append(lines, " "+StyleAccentBd.Render("/")+" "+TruncateText(prompt, innerW-4))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	switch {
	case loading && len(opts) == 0:
		lines = append(lines, " "+StyleDim.Render("loading repository "+string(kind)+"…"))
	case loadErr != "" && len(opts) == 0:
		lines = append(lines, " "+StyleBad.Render(TruncateText(loadErr, innerW-2)))
	case len(filtered) == 0:
		lines = append(lines, " "+StyleDim.Render("no matching "+string(kind)))
	default:
		start := 0
		if cursor >= maxRows {
			start = cursor - maxRows + 1
		}
		end := min(len(filtered), start+maxRows)
		for i := start; i < end; i++ {
			opt := filtered[i]
			marker := "  "
			if i == cursor {
				marker = StyleAccentBd.Render("▎ ")
			}
			box := StyleDim.Render("[ ]")
			if selected[opt.Key] {
				box = StyleOK.Render("[✓]")
			}
			lblStyle := StyleText
			if i == cursor {
				lblStyle = StyleBold
			}
			hint := ""
			if opt.Hint != "" {
				hint = " " + StyleDim.Render(TruncateText(opt.Hint, max(8, innerW-lipgloss.Width(opt.Label)-12)))
			}
			row := marker + box + " " + lblStyle.Render(TruncateText(opt.Label, max(10, innerW-10))) + hint
			lines = append(lines, TruncateText(row, innerW))
		}
	}

	lines = append(lines, "")
	footer := RenderKeycap("Space", "toggle", false) + "   " +
		RenderKeycap("Enter", "apply", true) + "   " +
		RenderKeycap("Esc", "cancel", false)
	if busy {
		footer = StyleAccent.Render("updating " + string(kind) + "…")
	}
	lines = append(lines, " "+footer)

	modalH := clampInt(len(lines)+2, 10, termH-4)
	title := fmt.Sprintf("%s #%d", kind, p.PR.Number)
	panel := RenderPanel(title, fmt.Sprintf("%d selected", len(selected)), "esc cancels", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderReactionModal renders the centered GitHub 8-reaction picker (+).
func RenderReactionModal(bg string, title string, existing []github.Reaction, idx int, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 74)
	modalH := clampInt(termH-6, 10, 12)
	innerW := modalW - 2

	reacted := make(map[string]bool, len(existing))
	for _, r := range existing {
		if r.ViewerReacted {
			reacted[r.Content] = true
		}
	}
	idx = clampInt(idx, 0, len(github.ReactionOptions)-1)

	var lines []string
	lines = append(lines, " "+StyleBold.Render(TruncateText(title, innerW-2)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	var row1, row2 []string
	for i, opt := range github.ReactionOptions {
		sel := i == idx
		active := reacted[opt.Content]
		lbl := fmt.Sprintf("[%d] %s %s", i+1, opt.Emoji, opt.Label)
		if active {
			lbl += " ✓"
		}
		st := StyleText
		if sel {
			st = StyleAccentBd
		} else if active {
			st = StyleOK
		}
		pill := st.Render(lbl)
		if i < 4 {
			row1 = append(row1, pill)
		} else {
			row2 = append(row2, pill)
		}
	}
	lines = append(lines, " "+strings.Join(row1, "  "))
	lines = append(lines, " "+strings.Join(row2, "  "))
	lines = append(lines, "")

	footer := RenderKeycap("1-8/Enter", "toggle reaction", true) + "   " + RenderKeycap("Esc", "cancel", false)
	if busy {
		footer = StyleAccent.Render("updating reaction…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel("react", "", "esc cancels", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderEditCommentModal renders the centered modal for editing an existing comment (e).
func RenderEditCommentModal(bg string, prNum int, body string, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 52, 80)
	modalH := clampInt(termH-6, 12, 15)
	innerW := modalW - 2

	var lines []string
	lines = append(lines, " "+StyleBold.Render(fmt.Sprintf("Edit comment on PR #%d", prNum)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	prompt := body + StyleAccentBd.Render("█")
	if body == "" {
		prompt = StyleDim.Render("comment body cannot be empty…")
	}
	lines = append(lines, " "+StyleAccentBd.Render(">")+" "+TruncateText(prompt, innerW-4))
	lines = append(lines, "")

	footer := RenderKeycap("Enter", "save edit", true) + "   " +
		RenderKeycap("Ctrl+E", "editor", false) + "   " +
		RenderKeycap("Esc", "cancel", false)
	if busy {
		footer = StyleAccent.Render("saving edit…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel(fmt.Sprintf("edit #%d", prNum), "", "esc cancels", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

// RenderDeleteCommentModal renders the confirmation modal before deleting a comment.
func RenderDeleteCommentModal(bg string, prNum int, preview string, busy bool, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 48, 74)
	modalH := clampInt(termH-6, 10, 13)
	innerW := modalW - 2

	snippet := strings.ReplaceAll(strings.TrimSpace(preview), "\n", " ")
	var lines []string
	lines = append(lines, " "+StyleBadBd.Render(fmt.Sprintf("Delete your comment on PR #%d?", prNum)))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))
	lines = append(lines, " "+StyleDim.Render(TruncateText(snippet, innerW-2)))
	lines = append(lines, "")

	footer := RenderKeycap("Enter/y", "delete comment", true) + "   " + RenderKeycap("Esc/n", "cancel", false)
	if busy {
		footer = StyleAccent.Render("deleting comment…")
	}
	lines = append(lines, " "+footer)

	panel := RenderPanel("delete comment", "", "esc cancels", ColorDim, modalW, modalH, true, ColorBad, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}

func formatReactionsLine(reactions []github.Reaction) string {
	if len(reactions) == 0 {
		return ""
	}
	var parts []string
	for _, r := range reactions {
		if r.Count <= 0 {
			continue
		}
		txt := fmt.Sprintf("%s %d", github.ReactionEmoji(r.Content), r.Count)
		if r.ViewerReacted {
			parts = append(parts, StyleAccentBd.Render("["+txt+"]"))
		} else {
			parts = append(parts, StyleDim.Render(txt))
		}
	}
	return strings.Join(parts, " ")
}
