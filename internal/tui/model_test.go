package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func drainModelCmds(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 100; steps++ {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil {
			continue
		}
		msg := cur()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		if _, isPoll := msg.(app.PollTickMsg); isPoll {
			continue
		}
		if _, isTick := msg.(uiTickMsg); isTick {
			continue
		}
		_, next := m.Update(msg)
		if next != nil {
			queue = append(queue, next)
		}
	}
}

func TestModelWideAndNarrowViewsAndNavigation(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, m.Init())

	// Default view is PRs with two-stage switcher.
	prView := m.View()
	for _, want := range []string{"gh-ship", "acme/storefront", "prs", "PR Checks", "Post-Merge", "jobs", "steps", "log"} {
		if !strings.Contains(prView, want) {
			t.Fatalf("default PR view missing %q", want)
		}
	}

	// Move to PR #14 (merged) via 'j', verify Post-Merge stage active and [t] switches to PR Checks.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	if ctrl.SelectedPR != 14 || ctrl.PRStage != github.StagePostMerge {
		t.Fatalf("expected PR #14 Post-Merge after j, got #%d stage=%s", ctrl.SelectedPR, ctrl.PRStage)
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	drainModelCmds(t, m, cmd)
	if ctrl.PRStage != github.StageChecks {
		t.Fatalf("expected PR Checks after 't', got %s", ctrl.PRStage)
	}

	// Switch to Builds view via 'v' and move to failed build.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	drainModelCmds(t, m, cmd)
	wideView := m.View()
	if !strings.Contains(wideView, "builds") || !strings.Contains(wideView, "build") {
		t.Fatalf("builds view missing expected panels:\n%s", wideView)
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	failView := m.View()
	if !strings.Contains(failView, "2 failures") {
		t.Fatalf("expected failure summary in view after j:\n%s", failView)
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	if !m.tall {
		t.Fatal("expected tall mode on 'z'")
	}
	tallView := m.View()
	if !strings.Contains(tallView, "show build") {
		t.Fatal("expected [z] show build button in tall log mode")
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.tall {
		t.Fatal("expected Esc to leave tall log mode")
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	helpView := m.View()
	if !m.helpVisible || !strings.Contains(helpView, "switch pr checks") || !strings.Contains(helpView, "gh-ship") {
		t.Fatal("expected help modal composited over background TUI on '?'")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Narrow terminal adapts cleanly without crashing.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 78, Height: 22})
	narrowView := m.View()
	if !strings.Contains(narrowView, "[1]") || !strings.Contains(narrowView, "[4]") {
		t.Fatalf("expected compact panel tabs in narrow mode:\n%s", narrowView)
	}

	// Repo menu filter & selection preserves dimmed background TUI.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	drainModelCmds(t, m, cmd)
	if !m.repoMenuOpen {
		t.Fatal("expected repo menu open on 'g'")
	}
	for _, r := range "api" {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	menuView := m.View()
	if !strings.Contains(menuView, "storefront-api") || !strings.Contains(menuView, "gh-ship") || !strings.Contains(menuView, "builds") {
		t.Fatalf("expected filtered storefront-api composited over background TUI:\n%s", menuView)
	}
}
