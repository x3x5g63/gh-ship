package tui

import (
	"github.com/charmbracelet/x/ansi"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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

	// Default view is PRs on Conversation tab with tabs embedded in top border (no [d] files button or details sidebar).
	prView := ansi.Strip(m.View().Content)
	for _, want := range []string{"gh-ship", "acme/storefront", "prs", "PR Checks", "Post-Merge", "Conversation", "Commits", "Files changed", "reviewers:", "v2.4 Checkout", "#412", "Testing notes"} {
		if !strings.Contains(prView, want) {
			t.Fatalf("default PR Conversation view missing %q:\n%s", want, prView)
		}
	}
	for _, unwanted := range []string{"earlier builds", "before, main", "┌─ details", "[d] files"} {
		if strings.Contains(prView, unwanted) {
			t.Fatalf("default PR view should not contain %q:\n%s", unwanted, prView)
		}
	}
	tabsInBorder := false
	for _, line := range strings.Split(prView, "\n") {
		if strings.Contains(line, "┌─") && strings.Contains(line, "Conversation") && strings.Contains(line, "Commits") && strings.Contains(line, "Files changed") {
			tabsInBorder = true
			break
		}
	}
	if !tabsInBorder {
		t.Fatalf("expected Conversation/Commits/Files changed embedded in panel top border:\n%s", prView)
	}

	// Switch to Commits tab via ']', verify commit list, then jump to Files changed via ']'.
	_, _ = m.Update(tea.KeyPressMsg{Code: ']', Text: string(']')})
	commitsView := ansi.Strip(m.View().Content)
	if m.prTab != PRTabCommits || !strings.Contains(commitsView, "9a2d5ef") || !strings.Contains(commitsView, "view runs") {
		t.Fatalf("expected Commits tab on ']':\n%s", commitsView)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: ']', Text: string(']')})
	filesTabView := ansi.Strip(m.View().Content)
	if m.prTab != PRTabFiles || !strings.Contains(filesTabView, "apple_pay_controller.js") || !strings.Contains(filesTabView, "files") {
		t.Fatalf("expected Files changed tab on second ']':\n%s", filesTabView)
	}

	// Navigate files via 'p' back to Overview (-1), and back to file 0 via 'n'.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: string('p')})
	overviewView := ansi.Strip(m.View().Content)
	if m.diffFileIdx != -1 || !strings.Contains(overviewView, "Highlights") {
		t.Fatalf("expected PR overview description on 'p', got idx=%d:\n%s", m.diffFileIdx, overviewView)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'n', Text: string('n')})
	if m.diffFileIdx != 0 {
		t.Fatalf("expected file 0 on 'n', got idx=%d", m.diffFileIdx)
	}

	// Switch back to Conversation tab via '[', test Conversation comment [i] and Draft [D] modals.
	_, _ = m.Update(tea.KeyPressMsg{Code: '[', Text: string('[')})
	_, _ = m.Update(tea.KeyPressMsg{Code: '[', Text: string('[')})
	if m.prTab != PRTabConversation {
		t.Fatalf("expected Conversation tab after two '[' presses, got %q", m.prTab)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'i', Text: string('i')})
	if !m.convModalOpen || !strings.Contains(ansi.Strip(m.View().Content), "comment #15") {
		t.Fatalf("expected Conversation comment modal on 'i' in Conversation tab")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	_, _ = m.Update(tea.KeyPressMsg{Code: 'D', Text: string('D')})
	if !m.draftModalOpen || !strings.Contains(ansi.Strip(m.View().Content), "draft #15") {
		t.Fatalf("expected Draft confirmation modal on 'D'")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	// Tall mode via 'z' in PRs view.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Text: string('z')})
	if !m.tall || !strings.Contains(ansi.Strip(m.View().Content), "show pr") {
		t.Fatalf("expected tall mode with 'show pr' button on 'z'")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.tall {
		t.Fatal("expected Esc to exit tall mode")
	}

	// Monitoring-only shortcuts (w, b, e, y, C) should not mutate state in PRs view.
	origWrap := m.wrap
	_, _ = m.Update(tea.KeyPressMsg{Code: 'w', Text: string('w')})
	if m.wrap != origWrap {
		t.Fatal("expected 'w' not to toggle log wrap in prs view")
	}

	_, _ = m.Update(tea.KeyPressMsg{Code: 'A', Text: string('A')})
	reviewView := ansi.Strip(m.View().Content)
	if !m.reviewModalOpen || !strings.Contains(reviewView, "review #15") || !strings.Contains(reviewView, "Approve") {
		t.Fatalf("expected review modal on 'A':\n%s", reviewView)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	_, _ = m.Update(tea.KeyPressMsg{Code: 'M', Text: string('M')})
	mergeView := ansi.Strip(m.View().Content)
	if !m.mergeModalOpen || !strings.Contains(mergeView, "merge #15") || !strings.Contains(mergeView, "squash") {
		t.Fatalf("expected merge modal on 'M':\n%s", mergeView)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	// Narrow terminal in PRs view shows 4 compact tabs ([1] prs, [2] conv, [3] commits, [4] files).
	_, _ = m.Update(tea.WindowSizeMsg{Width: 78, Height: 22})
	narrowPR := ansi.Strip(m.View().Content)
	if !strings.Contains(narrowPR, "[1]") || !strings.Contains(narrowPR, "[2]") || !strings.Contains(narrowPR, "[3]") || !strings.Contains(narrowPR, "[4]") {
		t.Fatalf("expected 4 compact tabs in narrow prs mode:\n%s", narrowPR)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	// Return focus to PRs list via 'h', move to PR #14 (merged) via 'j', verify Post-Merge stage active and [t] switches to PR Checks.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'h', Text: string('h')})
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	drainModelCmds(t, m, cmd)
	if ctrl.SelectedPR != 14 || ctrl.PRStage != github.StagePostMerge {
		t.Fatalf("expected PR #14 Post-Merge after j, got #%d stage=%s", ctrl.SelectedPR, ctrl.PRStage)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 't', Text: string('t')})
	drainModelCmds(t, m, cmd)
	if ctrl.PRStage != github.StageChecks {
		t.Fatalf("expected PR Checks after 't', got %s", ctrl.PRStage)
	}

	// Switch to Runs view via 'v' from PR #14 Checks: auto-focuses PR #14 commit and shows linked PR badge.
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'v', Text: string('v')})
	drainModelCmds(t, m, cmd)
	wideView := ansi.Strip(m.View().Content)
	if !strings.Contains(wideView, "runs") || !strings.Contains(wideView, "run") || !strings.Contains(wideView, "PR #14 checks") {
		t.Fatalf("runs view missing expected panels or linked PR badge:\n%s", wideView)
	}
	for range len(ctrl.Builds) {
		if b, ok := ctrl.SelectedBuild(); ok && b.State == "failure" {
			break
		}
		_, cmd = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
		drainModelCmds(t, m, cmd)
	}
	failView := ansi.Strip(m.View().Content)
	if !strings.Contains(failView, "2 failures") {
		t.Fatalf("expected failure summary in runs view:\n%s", failView)
	}

	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Text: string('z')})
	if !m.tall {
		t.Fatal("expected tall mode on 'z'")
	}
	tallView := ansi.Strip(m.View().Content)
	if !strings.Contains(tallView, "show run") {
		t.Fatal("expected [z] show run button in tall log mode")
	}

	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.tall {
		t.Fatal("expected Esc to leave tall log mode")
	}

	_, _ = m.Update(tea.KeyPressMsg{Code: '?', Text: string('?')})
	helpView := ansi.Strip(m.View().Content)
	if !m.helpVisible || !strings.Contains(helpView, "checks / post-merge") || !strings.Contains(helpView, "gh-ship") {
		t.Fatal("expected help modal composited over background TUI on '?'")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	// Narrow terminal in Runs view shows 4 compact tabs ([1]..[4]).
	_, _ = m.Update(tea.WindowSizeMsg{Width: 78, Height: 22})
	narrowView := ansi.Strip(m.View().Content)
	if !strings.Contains(narrowView, "[1]") || !strings.Contains(narrowView, "[4]") {
		t.Fatalf("expected compact panel tabs in narrow runs mode:\n%s", narrowView)
	}

	// Repo menu filter & selection preserves dimmed background TUI.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'g', Text: string('g')})
	drainModelCmds(t, m, cmd)
	if !m.repoMenuOpen {
		t.Fatal("expected repo menu open on 'g'")
	}
	for _, r := range "api" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	menuView := ansi.Strip(m.View().Content)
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

	// Jump to Files changed tab via 'd' (focuses 'files' ("steps") with file 0 selected).
	_, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: string('d')})
	if m.prTab != PRTabFiles || m.focusPanel != "steps" || m.diffFileIdx != 0 || ctrl.SelectedPR != 15 {
		t.Fatalf("expected Files changed tab focused on files (idx=0) on PR #15, got tab=%q focus=%q idx=%d pr=#%d", m.prTab, m.focusPanel, m.diffFileIdx, ctrl.SelectedPR)
	}

	// Arrow Down / j selects next file in 'files' panel without changing SelectedPR.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.diffFileIdx != 1 || ctrl.SelectedPR != 15 {
		t.Fatalf("expected Down in files panel to move diffFileIdx to 1 on PR #15, got idx=%d pr=#%d", m.diffFileIdx, ctrl.SelectedPR)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.diffFileIdx != 0 || ctrl.SelectedPR != 15 {
		t.Fatalf("expected Up in files panel to move diffFileIdx back to 0 on PR #15, got idx=%d pr=#%d", m.diffFileIdx, ctrl.SelectedPR)
	}

	// Arrow Right enters the 'diff' panel ("log") and j moves cursor to a code line.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.focusPanel != "log" {
		t.Fatalf("expected Right from files panel to focus diff (log), got %q", m.focusPanel)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	if m.diffCursorIdx != 2 {
		t.Fatalf("expected diffCursorIdx=2 after two j presses, got %d", m.diffCursorIdx)
	}

	// Select a multi-line range with 'V' + 'j' and open inline comment modal with 'i'.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'V', Text: string('V')})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'i', Text: string('i')})
	modalView := ansi.Strip(m.View().Content)
	if !m.inlineModalOpen || !strings.Contains(modalView, "comment L") {
		t.Fatalf("expected inline comment modal on 'i':\n%s", modalView)
	}

	// Switch to draft mode via Tab, type comment body, press Enter.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	for _, r := range "check nil session" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	diffWithDraft := ansi.Strip(m.View().Content)
	if !strings.Contains(diffWithDraft, "review(1)") || !strings.Contains(diffWithDraft, "check nil session") {
		t.Fatalf("expected pending inline draft in diff view:\n%s", diffWithDraft)
	}

	// Open Review modal [A] (shows attached draft) and submit it.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'A', Text: string('A')})
	reviewView := ansi.Strip(m.View().Content)
	if !strings.Contains(reviewView, "1 inline comment(s) attached") {
		t.Fatalf("expected inline comment badge in review modal:\n%s", reviewView)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if len(m.draftComments[15]) != 0 {
		t.Fatalf("expected drafts cleared after submit, got %d", len(m.draftComments[15]))
	}
	afterSubmit := ansi.Strip(m.View().Content)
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
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	drainModelCmds(t, m, cmd)
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	drainModelCmds(t, m, cmd)
	if ctrl.SelectedPR != 13 {
		t.Fatalf("expected SelectedPR=13, got #%d", ctrl.SelectedPR)
	}

	_, _ = m.Update(tea.KeyPressMsg{Code: 'X', Text: string('X')})
	setupView := ansi.Strip(m.View().Content)
	if !m.conflictModalOpen || !strings.Contains(setupView, "resolve conflicts #13") || !strings.Contains(setupView, "Merge origin/main") {
		t.Fatalf("expected conflict setup modal:\n%s", setupView)
	}

	// Start isolated worktree merge resolution.
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	editorView := ansi.Strip(m.View().Content)
	if ctrl.ConflictSession == nil || !strings.Contains(editorView, "order_total.rb") || !strings.Contains(editorView, "<<<<<<< OURS") {
		t.Fatalf("expected conflict editor modal with order_total.rb:\n%s", editorView)
	}

	// Resolve first file with Ours ('1'), move to second file ('j'), resolve with Theirs ('2').
	_, cmd = m.Update(tea.KeyPressMsg{Code: '1', Text: string('1')})
	drainModelCmds(t, m, cmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	_, cmd = m.Update(tea.KeyPressMsg{Code: '2', Text: string('2')})
	drainModelCmds(t, m, cmd)
	readyView := ansi.Strip(m.View().Content)
	if !strings.Contains(readyView, "all files resolved") {
		t.Fatalf("expected all files resolved state:\n%s", readyView)
	}

	// Trigger push confirmation guardrail via 'P', then confirm with Enter.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'P', Text: string('P')})
	confirmView := ansi.Strip(m.View().Content)
	if !m.conflictModal.ConfirmPush || !strings.Contains(confirmView, "Confirm remote push for PR #13") {
		t.Fatalf("expected push confirmation guardrail:\n%s", confirmView)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if m.conflictModalOpen || ctrl.ConflictSession != nil {
		t.Fatalf("expected conflict modal closed and session cleaned up after push")
	}
	p13, _ := ctrl.SelectedPRPipeline()
	if p13.PR.Mergeable != "MERGEABLE" {
		t.Fatalf("expected PR #13 MERGEABLE after conflict push, got %q", p13.PR.Mergeable)
	}
}

func TestRerunModalInRunsViewOnly(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, m.Init())

	// In PRs view, select failing PR #13: verify narrower prs column, no [R] rerun button, and 'R' is a no-op.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	drainModelCmds(t, m, cmd)
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	drainModelCmds(t, m, cmd)
	pr13View := ansi.Strip(m.View().Content)
	if m.regions.BuildsRect.W > 34 {
		t.Fatalf("expected narrower prs column width <= 34, got %d", m.regions.BuildsRect.W)
	}
	if strings.Contains(pr13View, "[R] rerun") {
		t.Fatalf("expected [R] rerun removed from PRs view:\n%s", pr13View)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'R', Text: string('R')})
	if m.rerunModalOpen {
		t.Fatal("expected 'R' not to open rerun modal in PRs view")
	}

	// Switch to Runs view ('v'), advance to failed build, open [R] modal, switch to 'Rerun all jobs', confirm with 'y'.
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'v', Text: string('v')})
	drainModelCmds(t, m, cmd)
	for range len(ctrl.Builds) {
		if b, ok := ctrl.SelectedBuild(); ok && b.State == "failure" {
			break
		}
		_, cmd = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
		drainModelCmds(t, m, cmd)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'R', Text: string('R')})
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	runsRerunView := ansi.Strip(m.View().Content)
	if !m.rerunModalOpen || !strings.Contains(runsRerunView, "confirm rerun all jobs") {
		t.Fatalf("expected 'confirm rerun all jobs' in runs view rerun modal:\n%s", runsRerunView)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Text: string('y')})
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
	_, _ = m.Update(tea.KeyPressMsg{Code: 'A', Text: string('A')})
	view := ansi.Strip(m.View().Content)
	if m.reviewEventIdx != 2 || !strings.Contains(view, "self-authored PR") {
		t.Fatalf("expected self-PR review to default to Comment (idx=2):\n%s", view)
	}

	// Empty Comment review without inline drafts is guarded with a toast instead of firing 422.
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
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

	// Select PR #13 (has pre-seeded inline comment L14-16 on order_total.rb) and jump to Files changed via 'd'.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	drainModelCmds(t, m, cmd)
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	drainModelCmds(t, m, cmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: string('d')})

	// Move cursor into diff panel and down to line 14..16 where the thread sits.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	for range 5 {
		_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	}
	before := ansi.Strip(m.View().Content)
	if !strings.Contains(before, "💬") || !strings.Contains(before, "resolve") || !strings.Contains(before, "▾ app/models") {
		t.Fatalf("expected directory header, unresolved 💬 comment, and [x] resolve button:\n%s", before)
	}

	// Press 's' to mark order_total.rb as VIEWED, updating corner to 1/2 viewed.
	_, cmd = m.Update(tea.KeyPressMsg{Code: 's', Text: string('s')})
	drainModelCmds(t, m, cmd)
	afterViewed := ansi.Strip(m.View().Content)
	if !strings.Contains(afterViewed, "1/2 viewed") {
		t.Fatalf("expected 1/2 viewed after pressing 's':\n%s", afterViewed)
	}

	// Press 'i' on the commented line to open reply-to-thread modal and post a reply.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'i', Text: string('i')})
	replyModal := ansi.Strip(m.View().Content)
	if !m.inlineModalOpen || m.inlineMode != InlineModeReply || !strings.Contains(replyModal, "reply to thread") {
		t.Fatalf("expected reply-to-thread modal on 'i':\n%s", replyModal)
	}
	for _, r := range "subtotal only" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	afterReply := ansi.Strip(m.View().Content)
	if !strings.Contains(afterReply, "↳ @mira: subtotal only") {
		t.Fatalf("expected nested thread reply rendered on diff:\n%s", afterReply)
	}

	// Press 'x' to resolve the review thread.
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'x', Text: string('x')})
	drainModelCmds(t, m, cmd)
	afterResolve := ansi.Strip(m.View().Content)
	if !strings.Contains(afterResolve, "✓ [resolved]") || !strings.Contains(afterResolve, "unresolve") {
		t.Fatalf("expected ✓ [resolved] and [x] unresolve after pressing x:\n%s", afterResolve)
	}

	// Press 'x' again to reopen the review thread.
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'x', Text: string('x')})
	drainModelCmds(t, m, cmd)
	afterReopen := ansi.Strip(m.View().Content)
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
	initial := ansi.Strip(m.View().Content)
	if !strings.Contains(initial, "behind main") || !strings.Contains(initial, "update") {
		t.Fatalf("expected behind main badge and update button for PR #15:\n%s", initial)
	}

	// Open Merge modal [M]: shows BEHIND warning + [U] update branch footer.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'M', Text: string('M')})
	mergeView := ansi.Strip(m.View().Content)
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
	_, _ = m.Update(tea.KeyPressMsg{Code: 'U', Text: string('U')})
	if m.mergeModalOpen || !m.updateModalOpen {
		t.Fatalf("expected U from merge modal to open updateModalOpen, got merge=%v update=%v", m.mergeModalOpen, m.updateModalOpen)
	}
	updateView := ansi.Strip(m.View().Content)
	if !strings.Contains(updateView, "update #15") || !strings.Contains(updateView, "confirm update branch") {
		t.Fatalf("expected update branch confirmation modal:\n%s", updateView)
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	p15After, _ := ctrl.SelectedPRPipeline()
	if p15After.PR.IsBehind() || p15After.PR.MergeStateStatus != "CLEAN" {
		t.Fatalf("expected PR #15 CLEAN after confirming update branch, got %+v", p15After.PR)
	}
}

func TestCommentEditorDoneUpdatesModalBody(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	m.convModalOpen = true
	tmp := t.TempDir() + "/draft.md"
	if err := os.WriteFile(tmp, []byte("hello from $EDITOR\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	_, _ = m.Update(commentEditorDoneMsg{target: "conv", path: tmp})
	if m.convCommentBody != "hello from $EDITOR" {
		t.Fatalf("expected convCommentBody from editor, got %q", m.convCommentBody)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("expected temp file to be removed, stat err=%v", err)
	}
}

func TestSplitDiffAndMentionCompletion(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 42})
	drainModelCmds(t, m, ctrl.Init())

	_, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: string('d')})
	_, _ = m.Update(tea.KeyPressMsg{Code: '|', Text: string('|')})
	if !m.diffSplit {
		t.Fatal("expected '|' to toggle diffSplit on Files changed tab")
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "unified") || !strings.Contains(view, "│") {
		t.Fatalf("expected split diff view with unified toggle:\n%s", view)
	}

	ctrl.CurrentUser = "tester"
	m.convModalOpen = true
	m.convCommentBody = "cc @mi"
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.convCommentBody != "cc @mira " {
		t.Fatalf("expected @mention completion to '@mira ', got %q", m.convCommentBody)
	}
}

func TestMetadataPickersEditDeleteReactionsAndPendingReview(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m := NewModel(ctrl)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m, ctrl.Init())

	// 1. Open Labels picker [L], toggle a label, and apply.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'L', Text: string('L')})
	drainModelCmds(t, m, cmd)
	if !m.metaModalOpen || m.metaKind != MetaLabels {
		t.Fatalf("expected Labels picker open, got open=%v kind=%q", m.metaModalOpen, m.metaKind)
	}
	// Toggle 4th label ("bug", index 3 -> move down 3 times, space, enter).
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	_, _ = m.Update(tea.KeyPressMsg{Code: ' ', Text: string(' ')})
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if m.metaModalOpen {
		t.Fatal("expected Labels picker to close after Enter")
	}
	det, ok := ctrl.PRDetail(15)
	if !ok {
		t.Fatal("expected PR #15 detail")
	}
	hasBug := false
	for _, lb := range det.Labels {
		if lb.Name == "bug" {
			hasBug = true
		}
	}
	if !hasBug {
		t.Fatalf("expected 'bug' label applied to PR #15, got %+v", det.Labels)
	}

	// 2. Open Reviewers picker [W] and Assignees picker [P] to verify both load and apply.
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'W', Text: string('W')})
	drainModelCmds(t, m, cmd)
	if !m.metaModalOpen || m.metaKind != MetaReviewers {
		t.Fatalf("expected Reviewers picker open, got open=%v kind=%q", m.metaModalOpen, m.metaKind)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: ' ', Text: string(' ')}) // toggle first reviewer
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)

	_, cmd = m.Update(tea.KeyPressMsg{Code: 'P', Text: string('P')})
	drainModelCmds(t, m, cmd)
	if !m.metaModalOpen || m.metaKind != MetaAssignees {
		t.Fatalf("expected Assignees picker open, got open=%v kind=%q", m.metaModalOpen, m.metaKind)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	_, _ = m.Update(tea.KeyPressMsg{Code: ' ', Text: string(' ')}) // add tomas
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	detAfter, _ := ctrl.PRDetail(15)
	if len(detAfter.Assignees) < 2 {
		t.Fatalf("expected >=2 assignees after adding tomas, got %+v", detAfter.Assignees)
	}

	// 3. React [+] to PR #15 description with THUMBS_UP ('1').
	_ = ansi.Strip(m.View().Content) // populate convCards
	_, _ = m.Update(tea.KeyPressMsg{Code: '+', Text: string('+')})
	if !m.reactionModalOpen {
		t.Fatal("expected '+' to open reaction picker on PR description")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: '1', Text: string('1')})
	drainModelCmds(t, m, cmd)
	detReact, _ := ctrl.PRDetail(15)
	if len(detReact.BodyReactions) == 0 || detReact.BodyReactions[0].Content != "THUMBS_UP" {
		t.Fatalf("expected THUMBS_UP reaction recorded on PR #15, got %+v", detReact.BodyReactions)
	}

	// 4. Post a conversation comment as @mira, focus it with '}', edit it with 'e', then delete it with 'x'.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'i', Text: string('i')})
	for _, r := range "original note" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	_ = ansi.Strip(m.View().Content) // refresh convCards
	for i := 0; i < 4; i++ {
		_, _ = m.Update(tea.KeyPressMsg{Code: '}', Text: "}"})
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'e', Text: string('e')})
	if !m.editModalOpen {
		t.Fatal("expected 'e' to open edit modal for own conversation comment")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	for _, r := range "edited note" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), "edited note") {
		t.Fatalf("expected edited comment body in Conversation view:\n%s", ansi.Strip(m.View().Content))
	}

	_ = ansi.Strip(m.View().Content)
	_, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: string('x')})
	if !m.deleteModalOpen {
		t.Fatal("expected 'x' to open delete confirmation for own conversation comment")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)
	if strings.Contains(ansi.Strip(m.View().Content), "edited note") {
		t.Fatalf("expected deleted comment to vanish from Conversation view:\n%s", ansi.Strip(m.View().Content))
	}

	// 5. Native GitHub Pending Review persistence & discard via Ctrl+X.
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'd', Text: string('d')})
	drainModelCmds(t, m, cmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: string('j')})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'i', Text: string('i')})
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // InlineModeDraft -> native Pending Review
	for _, r := range "pending persisted on github" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainModelCmds(t, m, cmd)

	// Recreate a fresh Model on the same DemoClient (simulating app restart): Pending Review must still be loaded!
	ctrl2 := app.NewController(demo, app.Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	m2 := NewModel(ctrl2)
	_, _ = m2.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainModelCmds(t, m2, ctrl2.Init())
	_, cmd = m2.Update(tea.KeyPressMsg{Code: 'd', Text: string('d')})
	drainModelCmds(t, m2, cmd)
	if ctrl2.PendingReviewCount(15) != 1 || !strings.Contains(ansi.Strip(m2.View().Content), "pending persisted on github") {
		t.Fatalf("expected pending review persisted on GitHub across restart, count=%d view:\n%s", ctrl2.PendingReviewCount(15), ansi.Strip(m2.View().Content))
	}

	// Discard pending review with Ctrl+X inside [A] review modal.
	_, _ = m2.Update(tea.KeyPressMsg{Code: 'A', Text: string('A')})
	_, cmd = m2.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	drainModelCmds(t, m2, cmd)
	if ctrl2.PendingReviewCount(15) != 0 {
		t.Fatalf("expected 0 pending review comments after discard, got %d", ctrl2.PendingReviewCount(15))
	}
}
