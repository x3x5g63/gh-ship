package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/github"
	"github.com/x3x5g63/gh-ship/internal/gitworktree"
)

func drainCmds(t *testing.T, c *Controller, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	queue := []tea.Cmd{cmd}
	steps := 0
	for len(queue) > 0 {
		steps++
		if steps > 100 {
			t.Fatal("exceeded max async command drain steps")
		}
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
		if _, isPoll := msg.(PollTickMsg); isPoll {
			continue
		}
		if next, handled := c.HandleMsg(msg); handled && next != nil {
			queue = append(queue, next)
		}
	}
}

func TestControllerWithDemoClient(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := NewController(demo, Options{
		Repo:        "acme/storefront",
		View:        ViewRuns,
		Demo:        true,
		NoNotify:    true,
		DisablePoll: true,
	})
	drainCmds(t, ctrl, ctrl.Init())

	if len(ctrl.Builds) != 16 {
		t.Fatalf("expected 16 demo builds, got %d", len(ctrl.Builds))
	}
	if !ctrl.Estimate.Active || !ctrl.Estimate.Known {
		t.Fatalf("expected active build with known estimate: %+v", ctrl.Estimate)
	}
	if len(ctrl.Jobs) == 0 || len(ctrl.LogLines) == 0 {
		t.Fatalf("expected jobs (%d) and running step logs (%d)", len(ctrl.Jobs), len(ctrl.LogLines))
	}

	// Move to the failed PR build (#13) and check auto-selected failed job + failures.
	drainCmds(t, ctrl, ctrl.MoveBuild(2))
	b, ok := ctrl.SelectedBuild()
	if !ok || b.State != "failure" {
		t.Fatalf("expected failed build selected, got %+v", b)
	}
	j, ok := ctrl.SelectedJob()
	if !ok || j.Name != "test" || j.State != "failure" {
		t.Fatalf("expected failed test job auto-selected, got %+v", j)
	}
	if len(ctrl.Failures) != 2 {
		t.Fatalf("expected 2 RSpec failures, got %d", len(ctrl.Failures))
	}
	report := ctrl.FailureReport()
	if !strings.Contains(report, "acme/storefront") || !strings.Contains(report, "spec/models/order_total_spec.rb:18") {
		t.Fatalf("unexpected FailureReport:\n%s", report)
	}

	// Jump to previous main build via [B] and back via [Shift+B].
	drainCmds(t, ctrl, ctrl.SelectPrevious())
	prevBuild, _ := ctrl.SelectedBuild()
	if prevBuild.SHA != "0d7b3e9" {
		t.Fatalf("expected previous main build 0d7b3e9, got %s", prevBuild.SHA)
	}
	drainCmds(t, ctrl, ctrl.SelectCameFrom())
	backBuild, _ := ctrl.SelectedBuild()
	if backBuild.SHA != "b83e01d" {
		t.Fatalf("expected return to b83e01d, got %s", backBuild.SHA)
	}

	// Filters: MainOnly, RunningOnly
	drainCmds(t, ctrl, ctrl.ToggleMain())
	if !ctrl.MainOnly() || len(ctrl.Builds) >= 16 {
		t.Fatalf("expected filtered main builds, got %d", len(ctrl.Builds))
	}
	drainCmds(t, ctrl, ctrl.ToggleMain())
	drainCmds(t, ctrl, ctrl.ToggleRunning())
	if !ctrl.RunningOnly || len(ctrl.Builds) > 3 {
		t.Fatalf("expected running filter active, got %d", len(ctrl.Builds))
	}
}

func TestControllerPRLifecycleDefaultViewAndAutoHandoff(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := NewController(demo, Options{
		Repo:        "acme/storefront",
		Demo:        true,
		NoNotify:    true,
		DisablePoll: true,
	})
	if ctrl.View != ViewPRs {
		t.Fatalf("expected default ViewPRs, got %q", ctrl.View)
	}
	drainCmds(t, ctrl, ctrl.Init())

	if len(ctrl.PRPipelines) != 5 {
		t.Fatalf("expected 5 demo PR pipelines, got %d", len(ctrl.PRPipelines))
	}
	if len(ctrl.Jobs) != 0 || len(ctrl.Steps) != 0 {
		t.Fatalf("expected prs view not to load jobs/steps monitoring panels, got jobs=%d steps=%d", len(ctrl.Jobs), len(ctrl.Steps))
	}
	if files, ok := ctrl.PRFiles(15); !ok || len(files) != 2 {
		t.Fatalf("expected selected PR #15 files auto-loaded in prs view, got ok=%v len=%d", ok, len(files))
	}
	if detail, ok := ctrl.PRDetail(15); !ok || detail.Number != 15 || len(detail.Timeline) != 4 || len(detail.Commits) != 1 {
		t.Fatalf("expected PR #15 detail auto-loaded in prs view, got ok=%v detail=%+v", ok, detail)
	}
	// Post a PR Conversation comment and toggle Draft <-> Ready.
	drainCmds(t, ctrl, ctrl.PostConversationComment(15, "Ready for final look"))
	if toast := ctrl.ConsumeToast(); !strings.Contains(toast, "posted comment") {
		t.Fatalf("expected conversation comment toast, got %q", toast)
	}
	if detail, ok := ctrl.PRDetail(15); !ok || len(detail.Timeline) != 5 {
		t.Fatalf("expected PR #15 timeline updated to 5 items, got ok=%v len=%d", ok, len(detail.Timeline))
	}
	drainCmds(t, ctrl, ctrl.ToggleDraftState(15, true))
	if p15, _ := ctrl.SelectedPRPipeline(); !p15.PR.Draft {
		t.Fatalf("expected PR #15 converted to draft, got %+v", p15.PR)
	}
	drainCmds(t, ctrl, ctrl.ToggleDraftState(15, false))
	if p15, _ := ctrl.SelectedPRPipeline(); p15.PR.Draft {
		t.Fatalf("expected PR #15 marked ready for review, got %+v", p15.PR)
	}
	drainCmds(t, ctrl, ctrl.ToggleFileViewed(15, "app/views/checkouts/show.html.erb", true))
	if d15, _ := ctrl.PRDetail(15); d15.ViewedFiles["app/views/checkouts/show.html.erb"] != "VIEWED" {
		t.Fatalf("expected show.html.erb VIEWED, got %+v", d15.ViewedFiles)
	}
	if url := ctrl.ShareURL(); !strings.Contains(url, "/pull/15") {
		t.Fatalf("expected ShareURL in prs view to return PR URL, got %q", url)
	}

	// Move to merged PR #14: auto-focuses Post-Merge stage on main, [t] switches to PR Checks.
	drainCmds(t, ctrl, ctrl.SelectPR(14))
	if ctrl.PRStage != github.StagePostMerge {
		t.Fatalf("expected merged PR #14 to default to Post-Merge stage, got %q", ctrl.PRStage)
	}
	postBuild, ok := ctrl.SelectedBuild()
	if !ok || postBuild.State != "running" || postBuild.SHA != "4f1c2ab" {
		t.Fatalf("expected Post-Merge build 4f1c2ab running, got %+v", postBuild)
	}
	// Jumping to runs view from PR #14 Post-Merge focuses commit 4f1c2ab and links back to PR #14.
	drainCmds(t, ctrl, ctrl.ToggleView())
	if ctrl.View != ViewRuns {
		t.Fatalf("expected ToggleView to enter ViewRuns, got %q", ctrl.View)
	}
	if b, ok := ctrl.SelectedBuild(); !ok || b.SHA != "4f1c2ab" {
		t.Fatalf("expected runs view focused on Post-Merge commit 4f1c2ab, got %+v", b)
	} else if linkedPR, linkedStage, linked := ctrl.LinkedPRForBuild(b); !linked || linkedPR.PR.Number != 14 || linkedStage != github.StagePostMerge {
		t.Fatalf("expected LinkedPRForBuild (#14, post_merge), got ok=%v pr=#%d stage=%q", linked, linkedPR.PR.Number, linkedStage)
	}
	drainCmds(t, ctrl, ctrl.ToggleView())
	if ctrl.View != ViewPRs || ctrl.SelectedPR != 14 || ctrl.PRStage != github.StagePostMerge {
		t.Fatalf("expected ToggleView back to PR #14 Post-Merge, got view=%q pr=#%d stage=%q", ctrl.View, ctrl.SelectedPR, ctrl.PRStage)
	}

	drainCmds(t, ctrl, ctrl.TogglePRStage())
	if ctrl.PRStage != github.StageChecks {
		t.Fatalf("expected TogglePRStage to switch to StageChecks, got %q", ctrl.PRStage)
	}
	checksBuild, ok := ctrl.SelectedBuild()
	if !ok || checksBuild.State != "success" || checksBuild.SHA != "c07a3de" {
		t.Fatalf("expected PR Checks build c07a3de passed, got %+v", checksBuild)
	}
	drainCmds(t, ctrl, ctrl.ToggleView())
	if b, ok := ctrl.SelectedBuild(); !ok || b.SHA != "c07a3de" {
		t.Fatalf("expected runs view focused on PR #14 Checks commit c07a3de, got %+v", b)
	} else if linkedPR, linkedStage, linked := ctrl.LinkedPRForBuild(b); !linked || linkedPR.PR.Number != 14 || linkedStage != github.StageChecks {
		t.Fatalf("expected LinkedPRForBuild (#14, checks), got ok=%v pr=#%d stage=%q", linked, linkedPR.PR.Number, linkedStage)
	}
	drainCmds(t, ctrl, ctrl.ToggleView())
	if ctrl.View != ViewPRs || ctrl.SelectedPR != 14 || ctrl.PRStage != github.StageChecks {
		t.Fatalf("expected ToggleView back to PR #14 Checks, got view=%q pr=#%d stage=%q", ctrl.View, ctrl.SelectedPR, ctrl.PRStage)
	}

	// Simulate open -> merged transition on PR #15 and verify automatic handoff to Post-Merge.
	ctrl.SelectPR(15)
	if ctrl.PRStage != github.StageChecks {
		t.Fatalf("expected open PR #15 on StageChecks, got %q", ctrl.PRStage)
	}
	mergedPRs := append([]github.PullRequest(nil), ctrl.AllPRs...)
	mergedPRs[0].State = "closed"
	mergedPRs[0].Merged = true
	mergedPRs[0].MergedAt = time.Now().UTC().Format(time.RFC3339)
	mergedPRs[0].MergeCommitSHA = "newmerge123"
	ctrl.applyPullRequests(mergedPRs)
	if ctrl.PRStage != github.StagePostMerge {
		t.Fatalf("expected auto-handoff to StagePostMerge upon merge, got %q", ctrl.PRStage)
	}

	// PR filters: open, mine (@mira), active
	drainCmds(t, ctrl, ctrl.TogglePROpen())
	if len(ctrl.PRPipelines) >= 5 {
		t.Fatalf("expected open filter to hide closed unmerged PRs, got %d", len(ctrl.PRPipelines))
	}
	drainCmds(t, ctrl, ctrl.TogglePROpen())
	drainCmds(t, ctrl, ctrl.TogglePRMine())
	if ctrl.CurrentUser != "mira" {
		t.Fatalf("expected CurrentUser mira, got %q", ctrl.CurrentUser)
	}
	drainCmds(t, ctrl, ctrl.TogglePRMine())

	// Fetch PR files, submit review, and merge PR #15.
	drainCmds(t, ctrl, ctrl.FetchPRFiles(15))
	files, ok := ctrl.PRFiles(15)
	if !ok || len(files) != 2 {
		t.Fatalf("expected 2 PR files cached for #15, got ok=%v len=%d", ok, len(files))
	}
	drainCmds(t, ctrl, ctrl.SubmitReview(15, github.ReviewApprove, "LGTM", []github.PRComment{
		{
			Path: "app/javascript/controllers/apple_pay_controller.js",
			Side: "RIGHT",
			Line: 3,
			Body: "nice controller",
		},
	}))
	if toast := ctrl.ConsumeToast(); !strings.Contains(toast, "approve") {
		t.Fatalf("expected approve toast, got %q", toast)
	}
	p15, _ := ctrl.SelectedPRPipeline()
	if p15.PR.ReviewDecision != "APPROVED" {
		t.Fatalf("expected PR #15 ReviewDecision APPROVED, got %q", p15.PR.ReviewDecision)
	}
	if cms := ctrl.PRComments(15); len(cms) != 1 || cms[0].Line != 3 {
		t.Fatalf("expected 1 inline review comment cached on PR #15, got %#v", cms)
	}
	drainCmds(t, ctrl, ctrl.PostInlineComment(15, p15.PR.HeadSHA, github.PRComment{
		Path:      "app/javascript/controllers/apple_pay_controller.js",
		Side:      "RIGHT",
		StartSide: "RIGHT",
		StartLine: 5,
		Line:      7,
		Body:      "check availability",
	}))
	if cms := ctrl.PRComments(15); len(cms) != 2 || cms[1].StartLine != 5 || cms[1].Line != 7 {
		t.Fatalf("expected multi-line inline comment cached on PR #15, got %#v", cms)
	}

	// Verify conflicting PR #13 merge returns error without merging.
	drainCmds(t, ctrl, ctrl.SelectPR(13))
	drainCmds(t, ctrl, ctrl.MergePR(13, github.MergeMethodSquash, ""))
	if toast := ctrl.ConsumeToast(); !strings.Contains(toast, "action failed") {
		t.Fatalf("expected conflict merge failure toast, got %q", toast)
	}

	// Resolve PR #13 conflicts via isolated worktree manager and verify PR #13 becomes MERGEABLE.
	drainCmds(t, ctrl, ctrl.StartConflictResolution(13, gitworktree.StrategyMerge))
	if ctrl.ConflictSession == nil || ctrl.ConflictSession.RemainingCount() != 2 {
		t.Fatalf("expected active conflict session with 2 files for PR #13, got %+v err=%q", ctrl.ConflictSession, ctrl.ConflictError)
	}
	for _, cf := range ctrl.ConflictSession.Files {
		drainCmds(t, ctrl, ctrl.ResolveConflictChoice(cf.Path, 0, gitworktree.ChoiceOurs))
	}
	if !ctrl.ConflictSession.AllResolved() {
		t.Fatalf("expected all PR #13 conflicts resolved, remaining=%d", ctrl.ConflictSession.RemainingCount())
	}
	drainCmds(t, ctrl, ctrl.CommitAndPushConflictResolution())
	if ctrl.ConflictSession != nil || ctrl.ConflictError != "" {
		t.Fatalf("expected conflict session cleared after push, got sess=%+v err=%q", ctrl.ConflictSession, ctrl.ConflictError)
	}
	p13, _ := ctrl.SelectedPRPipeline()
	if p13.PR.Mergeable != "MERGEABLE" {
		t.Fatalf("expected PR #13 Mergeable=MERGEABLE after push, got %q", p13.PR.Mergeable)
	}

	// Merge open PR #15 via fresh demo client and verify Post-Merge stage auto-focuses.
	demo2 := github.NewDemoClient(time.Now())
	ctrl2 := NewController(demo2, Options{Repo: "acme/storefront", Demo: true, NoNotify: true, DisablePoll: true})
	drainCmds(t, ctrl2, ctrl2.Init())
	drainCmds(t, ctrl2, ctrl2.MergePR(15, github.MergeMethodSquash, "Ship Apple Pay"))
	if toast := ctrl2.ConsumeToast(); !strings.Contains(toast, "merged") {
		t.Fatalf("expected merge toast, got %q", toast)
	}
	if ctrl2.PRStage != github.StagePostMerge {
		t.Fatalf("expected Post-Merge stage after merge, got %q", ctrl2.PRStage)
	}

	// Verify RerunScope and RerunRuns work in both PRs view and Runs view.
	drainCmds(t, ctrl2, ctrl2.SelectPR(13))
	scopePR, ok := ctrl2.CurrentRerunScope()
	if !ok || !scopePR.CanRerunFailed() || len(scopePR.FailedRuns) != 1 {
		t.Fatalf("expected 1 failed rerun target on PR #13, got ok=%v scope=%+v", ok, scopePR)
	}
	drainCmds(t, ctrl2, ctrl2.RerunRuns([]int64{scopePR.FailedRuns[0].ID}, scopePR.Build.FullSHA, true))
	if toast := ctrl2.ConsumeToast(); !strings.Contains(toast, "re-running failed jobs") {
		t.Fatalf("expected rerun toast, got %q", toast)
	}
	p13Again, _ := ctrl2.SelectedPRPipeline()
	if !github.IsActive(p13Again.Checks.State) {
		t.Fatalf("expected PR #13 checks active after rerun, got %q", p13Again.Checks.State)
	}

	drainCmds(t, ctrl2, ctrl2.ToggleView())
	// Move to commit #5 (failed main build b83e01d / d2f6a85).
	for range len(ctrl2.Builds) {
		if b, ok := ctrl2.SelectedBuild(); ok && b.State == "failure" {
			break
		}
		drainCmds(t, ctrl2, ctrl2.MoveBuild(1))
	}
	scopeRun, ok := ctrl2.CurrentRerunScope()
	if !ok || !scopeRun.CanRerunFailed() {
		t.Fatalf("expected failed rerun scope in runs view, got ok=%v scope=%+v", ok, scopeRun)
	}
	drainCmds(t, ctrl2, ctrl2.RerunRuns([]int64{scopeRun.FailedRuns[0].ID}, scopeRun.Build.FullSHA, false))
	if b, _ := ctrl2.SelectedBuild(); !github.IsActive(b.State) {
		t.Fatalf("expected run build active after rerun all, got %q", b.State)
	}

	// Verify fetching and toggling GraphQL review thread resolution on PR #13.
	drainCmds(t, ctrl2, ctrl2.ToggleView())
	drainCmds(t, ctrl2, ctrl2.FetchPRFiles(13))
	cms13 := ctrl2.PRComments(13)
	if len(cms13) != 1 || cms13[0].ThreadID != "PRRT_demo_5001" || cms13[0].Resolved {
		t.Fatalf("expected unresolved PRRT_demo_5001 comment on PR #13, got %+v", cms13)
	}
	drainCmds(t, ctrl2, ctrl2.ToggleResolveReviewThread(13, "PRRT_demo_5001", true))
	if cms := ctrl2.PRComments(13); len(cms) != 1 || !cms[0].Resolved {
		t.Fatalf("expected PRRT_demo_5001 resolved=true, got %+v", cms)
	}
	drainCmds(t, ctrl2, ctrl2.ToggleResolveReviewThread(13, "PRRT_demo_5001", false))
	if cms := ctrl2.PRComments(13); len(cms) != 1 || cms[0].Resolved {
		t.Fatalf("expected PRRT_demo_5001 resolved=false after reopen, got %+v", cms)
	}
}

func TestControllerLatestBranchBuildAndUpdatePRBranch(t *testing.T) {
	demo := github.NewDemoClient(time.Now())
	ctrl := NewController(demo, Options{
		Repo:        "acme/storefront",
		Demo:        true,
		NoNotify:    true,
		DisablePoll: true,
	})
	drainCmds(t, ctrl, ctrl.Init())

	// LatestBranchBuild ignores pull_request runs and returns the latest push build on main (4f1c2ab).
	mainBuild, ok := ctrl.LatestBranchBuild("main")
	if !ok || mainBuild.SHA != "4f1c2ab" || mainBuild.Event != "push" {
		t.Fatalf("expected latest main push build 4f1c2ab, got ok=%v build=%+v", ok, mainBuild)
	}

	p15, ok := ctrl.SelectedPRPipeline()
	if !ok || !p15.PR.IsBehind() {
		t.Fatalf("expected PR #15 initially BEHIND, got %+v", p15.PR)
	}
	drainCmds(t, ctrl, ctrl.UpdatePRBranch(15, p15.PR.HeadSHA))
	if toast := ctrl.ConsumeToast(); !strings.Contains(toast, "updated PR #15") {
		t.Fatalf("expected update branch toast, got %q", toast)
	}
	p15After, _ := ctrl.SelectedPRPipeline()
	if p15After.PR.IsBehind() || p15After.PR.MergeStateStatus != "CLEAN" {
		t.Fatalf("expected PR #15 CLEAN after UpdatePRBranch, got %+v", p15After.PR)
	}
}
