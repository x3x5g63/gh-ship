package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	clean := ansi.Strip(got)
	path := filepath.Join("testdata", name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(clean), 0o644); err != nil {
			t.Fatalf("WriteFile(%s): %v", path, err)
		}
		return
	}
	wantBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v (run with UPDATE_GOLDEN=1 to generate)", path, err)
	}
	if string(wantBytes) != clean {
		t.Fatalf("golden mismatch for %s:\n--- WANT ---\n%s\n--- GOT ---\n%s", name, string(wantBytes), clean)
	}
}

func TestCommandPaletteFilterAndExecute(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, ctrl.Init())

	// Open palette with ':'.
	_, _ = m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
	if !m.paletteOpen {
		t.Fatal("expected ':' to open command palette")
	}

	// Filter to "merge".
	for _, r := range "merge" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	paletteView := m.View().Content
	if !strings.Contains(paletteView, "command palette") || !strings.Contains(paletteView, "Merge pull request") {
		t.Fatalf("expected Merge pull request in filtered palette:\n%s", paletteView)
	}

	// Press Enter to execute Merge pull request command.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.paletteOpen || !m.mergeModalOpen {
		t.Fatalf("expected Enter on palette to close palette and open merge modal, got palette=%v merge=%v", m.paletteOpen, m.mergeModalOpen)
	}
}

func TestPRViewGolden(t *testing.T) {
	demo := github.NewDemoClient(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, ctrl.Init())

	// Select PR #13 (which has inline review threads) and switch to Files changed tab.
	_, cmd1 := m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	drainModelCmds(t, m, cmd1)
	_, cmd2 := m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	drainModelCmds(t, m, cmd2)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	drainModelCmds(t, m, cmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})

	p13, ok := ctrl.SelectedPRPipeline()
	if !ok {
		t.Fatal("expected PR #13 selected")
	}
	files, okF := ctrl.PRFiles(p13.PR.Number)
	if !okF || len(files) == 0 {
		t.Fatalf("expected files for PR #%d", p13.PR.Number)
	}

	// 1. Unified diff with nested thread cards.
	unifiedRows := m.buildFilePatchVisualRows(p13, files[0], 100)
	var unifiedBuf strings.Builder
	for _, r := range unifiedRows {
		unifiedBuf.WriteString(r.rendered)
		unifiedBuf.WriteByte('\n')
	}
	assertGolden(t, "pr_diff_unified_threads", unifiedBuf.String())

	// 2. Side-by-side split diff.
	m.diffSplit = true
	splitRows := m.buildFilePatchVisualRows(p13, files[0], 130)
	var splitBuf strings.Builder
	for _, r := range splitRows {
		splitBuf.WriteString(r.rendered)
		splitBuf.WriteByte('\n')
	}
	assertGolden(t, "pr_diff_split", splitBuf.String())

	// 3. Command palette overlay.
	m.diffSplit = false
	paletteStr, _ := RenderCommandPaletteModal("", m.buildCommandPalette(), "merge", 0, 120, 36)
	assertGolden(t, "command_palette_merge", paletteStr)
}
