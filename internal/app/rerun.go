package app

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// RerunScope describes the currently eligible workflow runs for [R] rerun.
type RerunScope struct {
	Build      github.Build
	FailedRuns []github.Run // Completed runs in failure/cancelled state.
	AllRuns    []github.Run // Target runs when rerunning all jobs.
}

// CanRerunFailed reports whether any completed failed/cancelled run exists for Rerun failed jobs.
func (s RerunScope) CanRerunFailed() bool {
	return len(s.FailedRuns) > 0
}

// CanRerunAny reports whether at least one completed run can be re-triggered.
func (s RerunScope) CanRerunAny() bool {
	return len(s.AllRuns) > 0
}

type rerunMsg struct {
	repo    string
	fullSHA string
	runIDs  []int64
	toast   string
	err     error
}

// CurrentRerunScope resolves which completed runs belong to the selected PR stage or Run build.
func (c *Controller) CurrentRerunScope() (RerunScope, bool) {
	b, ok := c.SelectedBuild()
	if !ok || len(b.Runs) == 0 {
		return RerunScope{}, false
	}
	var failedRuns, completedRuns []github.Run
	for _, r := range b.Runs {
		if github.IsActive(r.State) || r.State == "skipped" {
			continue
		}
		completedRuns = append(completedRuns, r)
		if r.State == "failure" || r.State == "cancelled" {
			failedRuns = append(failedRuns, r)
		}
	}
	if len(completedRuns) == 0 {
		return RerunScope{}, false
	}

	// Prefer failed/cancelled runs when present so "Rerun all jobs" targets failing workflows
	// rather than re-triggering unrelated already-passing workflows on the same commit.
	allTargets := failedRuns
	if len(allTargets) == 0 {
		if job, hasJob := c.SelectedJob(); hasJob && !job.Expected {
			for _, r := range completedRuns {
				if r.ID == job.RunID {
					allTargets = []github.Run{r}
					break
				}
			}
		}
	}
	if len(allTargets) == 0 {
		allTargets = completedRuns
	}
	return RerunScope{
		Build:      b,
		FailedRuns: failedRuns,
		AllRuns:    allTargets,
	}, true
}

// RerunRuns triggers GitHub Actions rerun-failed-jobs or full rerun on the specified run IDs.
func (c *Controller) RerunRuns(runIDs []int64, fullSHA string, failedOnly bool) tea.Cmd {
	if c.Repo == "" || len(runIDs) == 0 || c.Rerunning {
		return nil
	}
	c.Rerunning = true
	repo := c.Repo
	ids := append([]int64(nil), runIDs...)
	suffix := "rerun"
	modeLbl := "all jobs"
	if failedOnly {
		suffix = "rerun-failed-jobs"
		modeLbl = "failed jobs"
	}
	toast := fmt.Sprintf("re-running %s (%d workflow)", modeLbl, len(ids))
	if len(ids) > 1 {
		toast = fmt.Sprintf("re-running %s (%d workflows)", modeLbl, len(ids))
	}
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, id := range ids {
			path := fmt.Sprintf("repos/%s/actions/runs/%d/%s", repo, id, suffix)
			if _, err := c.client.Post(ctx, path, map[string]any{}); err != nil {
				return rerunMsg{repo: repo, err: err}
			}
		}
		return rerunMsg{
			repo:    repo,
			fullSHA: fullSHA,
			runIDs:  ids,
			toast:   toast,
		}
	}
}
