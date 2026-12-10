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

	wideView := m.View()
	for _, want := range []string{"gh-ship", "acme/storefront", "builds", "build", "jobs", "steps", "log"} {
		if !strings.Contains(wideView, want) {
			t.Fatalf("wide view missing %q", want)
		}
	}

	// Move to failed build via 'j', then toggle tall log 'z', help '?', and repo menu 'g'.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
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
	if !m.helpVisible || !strings.Contains(helpView, "next build") || !strings.Contains(helpView, "gh-ship") {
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
