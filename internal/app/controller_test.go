package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/github"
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
		View:        ViewBuilds,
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
	// Move to merged PR #14: auto-focuses Post-Merge stage on main, [t] switches to PR Checks.
	drainCmds(t, ctrl, ctrl.SelectPR(14))
	if ctrl.PRStage != github.StagePostMerge {
		t.Fatalf("expected merged PR #14 to default to Post-Merge stage, got %q", ctrl.PRStage)
	}
	postBuild, ok := ctrl.SelectedBuild()
	if !ok || postBuild.State != "running" || postBuild.SHA != "4f1c2ab" {
		t.Fatalf("expected Post-Merge build 4f1c2ab running, got %+v", postBuild)
	}
	drainCmds(t, ctrl, ctrl.TogglePRStage())
	if ctrl.PRStage != github.StageChecks {
		t.Fatalf("expected TogglePRStage to switch to StageChecks, got %q", ctrl.PRStage)
	}
	checksBuild, ok := ctrl.SelectedBuild()
	if !ok || checksBuild.State != "success" || checksBuild.SHA != "c07a3de" {
		t.Fatalf("expected PR Checks build c07a3de passed, got %+v", checksBuild)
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
}
