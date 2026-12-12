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

	// Default view is PRs with two-stage switcher and always-on Overview/Files/Diff (no jobs/steps/log monitoring).
	prView := m.View()
	for _, want := range []string{"gh-ship", "acme/storefront", "prs", "PR Checks", "Post-Merge", "files", "diff", "Apple Pay express checkout"} {
		if !strings.Contains(prView, want) {
			t.Fatalf("default PR view missing %q:\n%s", want, prView)
		}
	}
	for _, unwanted := range []string{"earlier builds", "before, main"} {
		if strings.Contains(prView, unwanted) {
			t.Fatalf("default PR view should not contain monitoring metric %q:\n%s", unwanted, prView)
		}
	}

	// Navigate files via 'n' and back to Overview via 'p', open Review ('A') & Merge ('M') modals.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	diffView := m.View()
	if m.diffFileIdx != 0 || !strings.Contains(diffView, "apple_pay_controller.js") {
		t.Fatalf("expected file 0 diff on 'n', got idx=%d:\n%s", m.diffFileIdx, diffView)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	overviewView := m.View()
	if m.diffFileIdx != -1 || !strings.Contains(overviewView, "Apple Pay express checkout") {
		t.Fatalf("expected PR overview description on 'p', got idx=%d:\n%s", m.diffFileIdx, overviewView)
	}

	// Tall diff mode via 'z' in PRs view.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	if !m.tall || !strings.Contains(m.View(), "show pr") {
		t.Fatalf("expected tall diff mode with 'show pr' button on 'z'")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.tall {
		t.Fatal("expected Esc to exit tall diff mode")
	}

	// Monitoring-only shortcuts (w, b, e, y, C) should not mutate state in PRs view.
	origWrap := m.wrap
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if m.wrap != origWrap {
		t.Fatal("expected 'w' not to toggle log wrap in prs view")
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	reviewView := m.View()
	if !m.reviewModalOpen || !strings.Contains(reviewView, "review #15") || !strings.Contains(reviewView, "Approve") {
		t.Fatalf("expected review modal on 'A':\n%s", reviewView)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'M'}})
	mergeView := m.View()
	if !m.mergeModalOpen || !strings.Contains(mergeView, "merge #15") || !strings.Contains(mergeView, "squash") {
		t.Fatalf("expected merge modal on 'M':\n%s", mergeView)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Narrow terminal in PRs view shows 3 compact tabs ([1] prs, [2] files, [3] diff).
	_, _ = m.Update(tea.WindowSizeMsg{Width: 78, Height: 22})
	narrowPR := m.View()
	if !strings.Contains(narrowPR, "[1]") || !strings.Contains(narrowPR, "[2]") || !strings.Contains(narrowPR, "[3]") || strings.Contains(narrowPR, "[4]") {
		t.Fatalf("expected 3 compact tabs in narrow prs mode:\n%s", narrowPR)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	// Return focus to PRs list via 'h', move to PR #14 (merged) via 'j', verify Post-Merge stage active and [t] switches to PR Checks.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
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

	// Switch to Runs view via 'v' from PR #14 Checks: auto-focuses PR #14 commit and shows linked PR badge.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	drainModelCmds(t, m, cmd)
	wideView := m.View()
	if !strings.Contains(wideView, "runs") || !strings.Contains(wideView, "run") || !strings.Contains(wideView, "PR #14 checks") {
		t.Fatalf("runs view missing expected panels or linked PR badge:\n%s", wideView)
	}
	for range len(ctrl.Builds) {
		if b, ok := ctrl.SelectedBuild(); ok && b.State == "failure" {
			break
		}
		_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		drainModelCmds(t, m, cmd)
	}
	failView := m.View()
	if !strings.Contains(failView, "2 failures") {
		t.Fatalf("expected failure summary in runs view:\n%s", failView)
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	if !m.tall {
		t.Fatal("expected tall mode on 'z'")
	}
	tallView := m.View()
	if !strings.Contains(tallView, "show run") {
		t.Fatal("expected [z] show run button in tall log mode")
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.tall {
		t.Fatal("expected Esc to leave tall log mode")
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	helpView := m.View()
	if !m.helpVisible || !strings.Contains(helpView, "checks / post-merge") || !strings.Contains(helpView, "gh-ship") {
		t.Fatal("expected help modal composited over background TUI on '?'")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Narrow terminal in Runs view shows 4 compact tabs ([1]..[4]).
	_, _ = m.Update(tea.WindowSizeMsg{Width: 78, Height: 22})
	narrowView := m.View()
	if !strings.Contains(narrowView, "[1]") || !strings.Contains(narrowView, "[4]") {
		t.Fatalf("expected compact panel tabs in narrow runs mode:\n%s", narrowView)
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
	if !strings.Contains(menuView, "storefront-api") || !strings.Contains(menuView, "gh-ship") || !strings.Contains(menuView, "runs") {
		t.Fatalf("expected filtered storefront-api composited over background TUI:\n%s", menuView)
	}
}

func TestDiffNavigationAndInlineComments(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, ctrl.Init())

	// Default PRs view starts with Overview (-1); press Right to focus 'files' ("steps") and Down to select file 0.
	if m.diffFileIdx != -1 {
		t.Fatalf("expected initial diffFileIdx=-1 (overview), got %d", m.diffFileIdx)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.focusPanel != "steps" {
		t.Fatalf("expected Right from prs list to focus files (steps), got %q", m.focusPanel)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.diffFileIdx != 0 || ctrl.SelectedPR != 15 {
		t.Fatalf("expected Down in files panel to move diffFileIdx to 0 on PR #15, got idx=%d pr=#%d", m.diffFileIdx, ctrl.SelectedPR)
	}

	// Arrow Down / j selects next file in 'files' panel without changing SelectedPR.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.diffFileIdx != 1 || ctrl.SelectedPR != 15 {
		t.Fatalf("expected Down in files panel to move diffFileIdx to 1 on PR #15, got idx=%d pr=#%d", m.diffFileIdx, ctrl.SelectedPR)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.diffFileIdx != 0 || ctrl.SelectedPR != 15 {
		t.Fatalf("expected Up in files panel to move diffFileIdx back to 0 on PR #15, got idx=%d pr=#%d", m.diffFileIdx, ctrl.SelectedPR)
	}

	// Arrow Right enters the 'diff' panel ("log") and j moves cursor to a code line.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.focusPanel != "log" {
		t.Fatalf("expected Right from files panel to focus diff (log), got %q", m.focusPanel)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if m.diffCursorIdx != 2 {
		t.Fatalf("expected diffCursorIdx=2 after two j presses, got %d", m.diffCursorIdx)
	}

	// Select a multi-line range with 'V' + 'j' and open inline comment modal with 'i'.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'V'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	modalView := m.View()
	if !m.inlineModalOpen || !strings.Contains(modalView, "comment L") {
		t.Fatalf("expected inline comment modal on 'i':\n%s", modalView)
	}

	// Switch to draft mode via Tab, type comment body, press Enter.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	for _, r := range "check nil session" {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	diffWithDraft := m.View()
	if !strings.Contains(diffWithDraft, "review(1)") || !strings.Contains(diffWithDraft, "check nil session") {
		t.Fatalf("expected pending inline draft in diff view:\n%s", diffWithDraft)
	}

	// Open Review modal [A] (shows attached draft) and submit it.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	reviewView := m.View()
	if !strings.Contains(reviewView, "1 inline comment(s) attached") {
		t.Fatalf("expected inline comment badge in review modal:\n%s", reviewView)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if len(m.draftComments[15]) != 0 {
		t.Fatalf("expected drafts cleared after submit, got %d", len(m.draftComments[15]))
	}
	afterSubmit := m.View()
	if !strings.Contains(afterSubmit, "@mira") || !strings.Contains(afterSubmit, "check nil session") {
		t.Fatalf("expected submitted inline comment rendered on diff:\n%s", afterSubmit)
	}
}

func TestConflictResolutionModalFlow(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, m.Init())

	// Select conflicting PR #13 and open Conflict modal via 'X'.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	if ctrl.SelectedPR != 13 {
		t.Fatalf("expected SelectedPR=13, got #%d", ctrl.SelectedPR)
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	setupView := m.View()
	if !m.conflictModalOpen || !strings.Contains(setupView, "resolve conflicts #13") || !strings.Contains(setupView, "Merge origin/main") {
		t.Fatalf("expected conflict setup modal:\n%s", setupView)
	}

	// Start isolated worktree merge resolution.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	editorView := m.View()
	if ctrl.ConflictSession == nil || !strings.Contains(editorView, "order_total.rb") || !strings.Contains(editorView, "<<<<<<< OURS") {
		t.Fatalf("expected conflict editor modal with order_total.rb:\n%s", editorView)
	}

	// Resolve first file with Ours ('1'), move to second file ('j'), resolve with Theirs ('2').
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	drainModelCmds(t, m, cmd)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	drainModelCmds(t, m, cmd)
	readyView := m.View()
	if !strings.Contains(readyView, "all files resolved") {
		t.Fatalf("expected all files resolved state:\n%s", readyView)
	}

	// Trigger push confirmation guardrail via 'P', then confirm with Enter.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'P'}})
	confirmView := m.View()
	if !m.conflictModal.ConfirmPush || !strings.Contains(confirmView, "Confirm remote push for PR #13") {
		t.Fatalf("expected push confirmation guardrail:\n%s", confirmView)
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if m.conflictModalOpen || ctrl.ConflictSession != nil {
		t.Fatalf("expected conflict modal closed and session cleaned up after push")
	}
	p13, _ := ctrl.SelectedPRPipeline()
	if p13.PR.Mergeable != "MERGEABLE" {
		t.Fatalf("expected PR #13 MERGEABLE after conflict push, got %q", p13.PR.Mergeable)
	}
}

func TestRerunModalInPRsAndRunsViews(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, m.Init())

	// In PRs view, select failing PR #13: verify narrower prs column and [t]/[v]/[R] on one line, then open [R] modal.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	pr13View := m.View()
	if m.regions.BuildsRect.W > 34 {
		t.Fatalf("expected narrower prs column width <= 34, got %d", m.regions.BuildsRect.W)
	}
	foundSameLine := false
	for _, line := range strings.Split(pr13View, "\n") {
		if strings.Contains(line, "PR Checks") && strings.Contains(line, "stage") && strings.Contains(line, "runs") && strings.Contains(line, "rerun") {
			foundSameLine = true
			break
		}
	}
	if !foundSameLine {
		t.Fatalf("expected [t] stage, [v] runs, and [R] rerun on the same row:\n%s", pr13View)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'R'}})
	rerunView := m.View()
	if !m.rerunModalOpen || !strings.Contains(rerunView, "rerun #13") || !strings.Contains(rerunView, "Rerun failed jobs") || !strings.Contains(rerunView, "Rerun all jobs") {
		t.Fatalf("expected rerun confirmation modal in PRs view:\n%s", rerunView)
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if m.rerunModalOpen {
		t.Fatal("expected rerun modal closed after confirmation")
	}
	if p13, _ := ctrl.SelectedPRPipeline(); !github.IsActive(p13.Checks.State) {
		t.Fatalf("expected PR #13 checks running after rerun confirm, got %q", p13.Checks.State)
	}

	// Switch to Runs view ('v'), advance to failed build, open [R] modal, switch to 'Rerun all jobs', confirm with 'y'.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	drainModelCmds(t, m, cmd)
	for range len(ctrl.Builds) {
		if b, ok := ctrl.SelectedBuild(); ok && b.State == "failure" {
			break
		}
		_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		drainModelCmds(t, m, cmd)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'R'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	runsRerunView := m.View()
	if !m.rerunModalOpen || !strings.Contains(runsRerunView, "confirm rerun all jobs") {
		t.Fatalf("expected 'confirm rerun all jobs' in runs view rerun modal:\n%s", runsRerunView)
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	drainModelCmds(t, m, cmd)
	if b, _ := ctrl.SelectedBuild(); !github.IsActive(b.State) {
		t.Fatalf("expected run build running after 'y' confirmation, got %q", b.State)
	}
}

func TestSelfAuthoredPRDefaultsReviewToCommentAndGuardsEmpty(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, m.Init())

	// PR #15 is authored by mira == CurrentUser; [A] should default to [3] Comment and show self-PR note.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	view := m.View()
	if m.reviewEventIdx != 2 || !strings.Contains(view, "self-authored PR") {
		t.Fatalf("expected self-PR review to default to Comment (idx=2):\n%s", view)
	}

	// Empty Comment review without inline drafts is guarded with a toast instead of firing 422.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !m.reviewModalOpen || !strings.Contains(m.toastMsg, "needs summary") {
		t.Fatalf("expected empty Comment review guard, got cmd=%v open=%v toast=%q", cmd, m.reviewModalOpen, m.toastMsg)
	}
}

func TestDiffResolveAndUnresolveThread(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, m.Init())

	// Select PR #13 (has pre-seeded inline comment L14-16 on order_total.rb) and jump to file 0 via 'n'.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	drainModelCmds(t, m, cmd)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})

	// Move cursor into diff panel and down to line 14..16 where the thread sits.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	for range 5 {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	}
	before := m.View()
	if !strings.Contains(before, "💬") || !strings.Contains(before, "resolve") {
		t.Fatalf("expected unresolved 💬 comment and [x] resolve button:\n%s", before)
	}

	// Press 'x' to resolve the review thread.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	drainModelCmds(t, m, cmd)
	afterResolve := m.View()
	if !strings.Contains(afterResolve, "✓ [resolved]") || !strings.Contains(afterResolve, "unresolve") {
		t.Fatalf("expected ✓ [resolved] and [x] unresolve after pressing x:\n%s", afterResolve)
	}

	// Press 'x' again to reopen the review thread.
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	drainModelCmds(t, m, cmd)
	afterReopen := m.View()
	if !strings.Contains(afterReopen, "💬") {
		t.Fatalf("expected 💬 comment restored after second x:\n%s", afterReopen)
	}
}

func TestBehindWarningBaseFailureWarningAndUpdateBranchModal(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, m.Init())

	// PR #15 is BEHIND main: summary shows behind badge and [U] update button.
	initial := m.View()
	if !strings.Contains(initial, "behind main") || !strings.Contains(initial, "update") {
		t.Fatalf("expected behind main badge and update button for PR #15:\n%s", initial)
	}

	// Open Merge modal [M]: shows BEHIND warning + [U] update branch footer.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'M'}})
	mergeView := m.View()
	if !m.mergeModalOpen || !strings.Contains(mergeView, "branch is behind main") || !strings.Contains(mergeView, "update branch") {
		t.Fatalf("expected BEHIND warning in merge modal:\n%s", mergeView)
	}

	// Simulate failing base branch build and verify RenderMergeModal warns about post-merge CI.
	failingBase := github.Build{SHA: "deadbeef", Branch: "main", State: "failure"}
	p15, _ := ctrl.SelectedPRPipeline()
	warnView, _ := RenderMergeModal(m.renderMainView(140, 40), p15, &failingBase, ctrl.MergePolicy, 0, "", false, 140, 40)
	if !strings.Contains(warnView, "base branch main (deadbeef) is failing") {
		t.Fatalf("expected failing base branch warning in merge modal:\n%s", warnView)
	}

	// Press 'U' inside Merge modal to switch directly to Update Branch confirmation modal, then confirm.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'U'}})
	if m.mergeModalOpen || !m.updateModalOpen {
		t.Fatalf("expected U from merge modal to open updateModalOpen, got merge=%v update=%v", m.mergeModalOpen, m.updateModalOpen)
	}
	updateView := m.View()
	if !strings.Contains(updateView, "update #15") || !strings.Contains(updateView, "confirm update branch") {
		t.Fatalf("expected update branch confirmation modal:\n%s", updateView)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	p15After, _ := ctrl.SelectedPRPipeline()
	if p15After.PR.IsBehind() || p15After.PR.MergeStateStatus != "CLEAN" {
		t.Fatalf("expected PR #15 CLEAN after confirming update branch, got %+v", p15After.PR)
	}
}
