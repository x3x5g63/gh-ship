package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/state"
)

// CommandItem represents one entry in the ':' command palette.
type CommandItem struct {
	ID             string
	Title          string
	Group          string
	Keywords       string
	Shortcut       string
	DisabledReason string
	Run            func(m *Model) tea.Cmd
}

type scoredCommand struct {
	item  CommandItem
	score int
}

func (m *Model) buildCommandPalette() []CommandItem {
	var items []CommandItem
	if m.ctrl.View == app.ViewPRs {
		p, hasPR := m.ctrl.SelectedPRPipeline()
		isOpen := hasPR && p.PR.State == "open" && !p.PR.Merged

		items = append(items,
			CommandItem{
				ID: "pr.tab.conversation", Title: "Switch to Conversation tab", Group: "View",
				Keywords: "tab conversation timeline", Shortcut: "[",
				Run: func(m *Model) tea.Cmd { m.selectPRTab(PRTabConversation); return nil },
			},
			CommandItem{
				ID: "pr.tab.commits", Title: "Switch to Commits tab", Group: "View",
				Keywords: "tab commits history", Shortcut: "]",
				Run: func(m *Model) tea.Cmd { m.selectPRTab(PRTabCommits); return nil },
			},
			CommandItem{
				ID: "pr.tab.files", Title: "Switch to Files changed tab", Group: "View",
				Keywords: "tab files diff", Shortcut: "d",
				Run: func(m *Model) tea.Cmd { m.selectPRTab(PRTabFiles); return nil },
			},
			CommandItem{
				ID: "pr.stage", Title: "Toggle PR Checks / Post-Merge stage", Group: "Pull Request",
				Keywords: "stage checks post-merge", Shortcut: "t",
				Run: func(m *Model) tea.Cmd { return m.ctrl.TogglePRStage() },
			},
			CommandItem{
				ID: "pr.comment", Title: "New PR conversation comment", Group: "Comment",
				Keywords: "comment reply", Shortcut: "i",
				DisabledReason: boolReason(!isOpen, "PR is closed or merged"),
				Run:            func(m *Model) tea.Cmd { m.openConvCommentModal(); return nil },
			},
			CommandItem{
				ID: "pr.review", Title: "Submit PR review (Approve / Request Changes)", Group: "Review",
				Keywords: "approve request changes review", Shortcut: "A",
				DisabledReason: boolReason(!isOpen, "PR is closed or merged"),
				Run:            func(m *Model) tea.Cmd { m.openReviewModal(); return nil },
			},
			CommandItem{
				ID: "pr.draft", Title: "Toggle Draft / Ready for review", Group: "Pull Request",
				Keywords: "draft ready undraft", Shortcut: "D",
				DisabledReason: boolReason(!isOpen, "PR is closed or merged"),
				Run:            func(m *Model) tea.Cmd { m.openDraftModal(); return nil },
			},
			CommandItem{
				ID: "pr.update", Title: "Update branch from base", Group: "Pull Request",
				Keywords: "update rebase merge base behind", Shortcut: "U",
				DisabledReason: boolReason(!isOpen, "PR is closed or merged"),
				Run:            func(m *Model) tea.Cmd { m.openUpdateBranchModal(); return nil },
			},
			CommandItem{
				ID: "pr.conflicts", Title: "Resolve merge conflicts in isolated worktree", Group: "Pull Request",
				Keywords: "conflict resolve worktree", Shortcut: "X",
				DisabledReason: boolReason(!isOpen || p.PR.Mergeable != "CONFLICTING", "no conflicts on PR"),
				Run:            func(m *Model) tea.Cmd { m.openConflictModal(); return nil },
			},
			CommandItem{
				ID: "pr.merge", Title: "Merge pull request (squash / merge / rebase)", Group: "Pull Request",
				Keywords: "merge squash rebase land", Shortcut: "M",
				DisabledReason: boolReason(!isOpen, "PR is closed or merged"),
				Run:            func(m *Model) tea.Cmd { m.openMergeModal(); return nil },
			},
			CommandItem{
				ID: "pr.labels", Title: "Edit PR labels", Group: "Pull Request",
				Keywords: "labels tags metadata", Shortcut: "L",
				DisabledReason: boolReason(!hasPR, "no pull request selected"),
				Run:            func(m *Model) tea.Cmd { return m.openMetaPicker(MetaLabels) },
			},
			CommandItem{
				ID: "pr.reviewers", Title: "Request PR reviewers", Group: "Pull Request",
				Keywords: "reviewers request metadata", Shortcut: "W",
				DisabledReason: boolReason(!isOpen, "PR is closed or merged"),
				Run:            func(m *Model) tea.Cmd { return m.openMetaPicker(MetaReviewers) },
			},
			CommandItem{
				ID: "pr.assignees", Title: "Edit PR assignees", Group: "Pull Request",
				Keywords: "assignees people metadata", Shortcut: "P",
				DisabledReason: boolReason(!hasPR, "no pull request selected"),
				Run:            func(m *Model) tea.Cmd { return m.openMetaPicker(MetaAssignees) },
			},
			CommandItem{
				ID: "pr.react", Title: "React with emoji (+1 / heart / rocket ...)", Group: "Comment",
				Keywords: "reaction emoji thumbs up heart", Shortcut: "+",
				DisabledReason: boolReason(!hasPR, "no pull request selected"),
				Run:            func(m *Model) tea.Cmd { m.openReactionPicker(); return nil },
			},
			CommandItem{
				ID: "pr.comment.edit", Title: "Edit your focused comment", Group: "Comment",
				Keywords: "edit update comment", Shortcut: "e",
				DisabledReason: boolReason(!hasPR, "focus your comment first"),
				Run:            func(m *Model) tea.Cmd { m.openEditFocusedComment(); return nil },
			},
			CommandItem{
				ID: "pr.comment.delete", Title: "Delete your focused comment", Group: "Comment",
				Keywords: "delete remove comment", Shortcut: "x",
				DisabledReason: boolReason(!hasPR, "focus your comment first"),
				Run:            func(m *Model) tea.Cmd { m.openDeleteFocusedComment(); return nil },
			},
			CommandItem{
				ID: "pr.review.discard", Title: "Discard pending review", Group: "Review",
				Keywords: "discard delete pending review", Shortcut: "",
				DisabledReason: boolReason(!hasPR || !m.hasPendingReview(p.PR.Number), "no pending review"),
				Run:            func(m *Model) tea.Cmd { return m.ctrl.DiscardPendingReview(p.PR.Number) },
			},
		)

		if m.prTab == PRTabFiles {
			splitReason := ""
			if m.diffFileIdx < 0 {
				splitReason = "select a file first"
			}
			items = append(items, CommandItem{
				ID: "diff.split", Title: "Toggle Side-by-Side / Unified diff", Group: "Files",
				Keywords: "split side-by-side unified diff", Shortcut: "|",
				DisabledReason: splitReason,
				Run:            func(m *Model) tea.Cmd { m.diffSplit = !m.diffSplit; return nil },
			})
		}
	} else {
		scope, ok := m.ctrl.CurrentRerunScope()
		items = append(items,
			CommandItem{
				ID: "runs.rerun", Title: "Rerun failed / all workflow jobs", Group: "Checks",
				Keywords: "rerun retry workflow jobs", Shortcut: "R",
				DisabledReason: boolReason(!ok || !scope.CanRerunAny(), "no completed runs to rerun"),
				Run:            func(m *Model) tea.Cmd { m.openRerunModal(); return nil },
			},
			CommandItem{
				ID: "runs.failure.next", Title: "Jump to next failure in log", Group: "Checks",
				Keywords: "failure error jump", Shortcut: "e",
				Run: func(m *Model) tea.Cmd { m.jumpToFailure(m.failureIndex + 1); return nil },
			},
		)
	}

	items = append(items,
		CommandItem{
			ID: "app.switch_view", Title: "Switch between prs and runs view", Group: "View",
			Keywords: "prs runs ci view", Shortcut: "v",
			Run: func(m *Model) tea.Cmd { return m.switchView() },
		},
		CommandItem{
			ID: "app.tall", Title: "Toggle tall diff / log mode", Group: "View",
			Keywords: "tall zoom maximize", Shortcut: "z",
			Run: func(m *Model) tea.Cmd { m.toggleTall(); return nil },
		},
		CommandItem{
			ID: "app.repo", Title: "Switch GitHub repository", Group: "App",
			Keywords: "repo switch search", Shortcut: "g",
			Run: func(m *Model) tea.Cmd {
				m.repoMenuOpen = true
				m.repoQuery = ""
				m.repoSelected = 0
				m.repoScroll = 0
				return m.ctrl.FetchRepositories()
			},
		},
		CommandItem{
			ID: "app.copy_link", Title: "Copy GitHub URL", Group: "App",
			Keywords: "copy link url", Shortcut: "c",
			Run: func(m *Model) tea.Cmd { m.copyLink(); return nil },
		},
		CommandItem{
			ID: "app.open_github", Title: "Open in browser on GitHub", Group: "App",
			Keywords: "open browser github", Shortcut: "o",
			Run: func(m *Model) tea.Cmd {
				if url := m.ctrl.OpenURL(); url != "" {
					_ = state.OpenURL(context.Background(), url)
				}
				return nil
			},
		},
		CommandItem{
			ID: "app.help", Title: "Show keyboard shortcuts", Group: "App",
			Keywords: "help keys shortcuts", Shortcut: "?",
			Run: func(m *Model) tea.Cmd { m.helpVisible = !m.helpVisible; return nil },
		},
	)
	return items
}

func boolReason(cond bool, reason string) string {
	if cond {
		return reason
	}
	return ""
}

func filterCommands(items []CommandItem, query string) []CommandItem {
	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return items
	}
	tokens := strings.Fields(q)
	var scored []scoredCommand
	for _, it := range items {
		titleL := strings.ToLower(it.Title)
		kwL := strings.ToLower(it.Keywords + " " + it.Group)
		best := 0
		matchedAll := true
		for _, tok := range tokens {
			s := 0
			switch {
			case strings.HasPrefix(titleL, tok):
				s = 100
			case strings.Contains(titleL, " "+tok):
				s = 80
			case strings.Contains(titleL, tok):
				s = 60
			case strings.Contains(kwL, tok):
				s = 30
			default:
				matchedAll = false
			}
			if !matchedAll {
				break
			}
			if s > best {
				best = s
			}
		}
		if matchedAll {
			if it.DisabledReason != "" {
				best -= 10
			}
			scored = append(scored, scoredCommand{item: it, score: best})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].item.Title < scored[j].item.Title
	})
	out := make([]CommandItem, len(scored))
	for i, s := range scored {
		out[i] = s.item
	}
	return out
}

// RenderCommandPaletteModal renders the centered ':' command palette overlay.
func RenderCommandPaletteModal(bg string, items []CommandItem, query string, selIdx, termW, termH int) (string, Rect) {
	modalW := clampInt(termW-8, 48, 78)
	maxRows := clampInt(termH-10, 5, 12)
	innerW := modalW - 2

	filtered := filterCommands(items, query)
	if len(filtered) > 0 {
		selIdx = clampInt(selIdx, 0, len(filtered)-1)
	} else {
		selIdx = 0
	}

	var lines []string
	prompt := query + StyleAccentBd.Render("█")
	if query == "" {
		prompt = StyleDim.Render("type a command or keyword…")
	}
	lines = append(lines, " "+StyleAccentBd.Render(":")+" "+TruncateText(prompt, innerW-4))
	lines = append(lines, StyleDim.Render(strings.Repeat("─", innerW)))

	if len(filtered) == 0 {
		lines = append(lines, " "+StyleDim.Render("no matching commands"))
	} else {
		start := 0
		if selIdx >= maxRows {
			start = selIdx - maxRows + 1
		}
		end := min(len(filtered), start+maxRows)
		for i := start; i < end; i++ {
			it := filtered[i]
			marker := "  "
			if i == selIdx {
				marker = StyleAccentBd.Render("▎ ")
			}
			right := ""
			if it.DisabledReason != "" {
				right = StyleDim.Render("(" + it.DisabledReason + ")")
			} else if it.Shortcut != "" {
				right = StyleAccent.Render("[" + it.Shortcut + "]")
			}
			rightW := lipgloss.Width(right)
			titleMax := max(10, innerW-rightW-4)
			titleStr := TruncateText(it.Title, titleMax)
			tStyle := StyleText
			if it.DisabledReason != "" {
				tStyle = StyleDim
			} else if i == selIdx {
				tStyle = StyleBold
			}
			left := marker + tStyle.Render(titleStr)
			gap := max(1, innerW-lipgloss.Width(left)-rightW-1)
			lines = append(lines, left+strings.Repeat(" ", gap)+right+" ")
		}
	}

	lines = append(lines, "")
	footer := RenderKeycap("Enter", "run", true) + "   " +
		RenderKeycap("↑/↓", "select", false) + "   " +
		RenderKeycap("Esc", "close", false)
	lines = append(lines, " "+footer)

	modalH := clampInt(len(lines)+2, 8, termH-4)
	panel := RenderPanel("command palette", fmt.Sprintf("%d/%d", len(filtered), len(items)), "esc closes", ColorDim, modalW, modalH, true, ColorAccent, strings.Join(lines, "\n"))
	return OverlayPanel(bg, panel, termW, termH, true)
}
