package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/estimate"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func (c *Controller) applyPullRequests(prs []github.PullRequest) {
	c.AllPRs = prs
	c.LastUpdated = time.Now()
	c.rebuild()
}

func (c *Controller) allMergedRuns() []github.Run {
	runs := slices.Clone(c.listRuns)
	seen := make(map[int64]struct{}, len(runs))
	for _, r := range runs {
		seen[r.ID] = struct{}{}
	}
	for _, r := range c.extraRuns {
		if _, ok := seen[r.ID]; !ok {
			seen[r.ID] = struct{}{}
			runs = append(runs, r)
		}
	}
	for _, list := range c.prExtraRuns {
		for _, r := range list {
			if _, ok := seen[r.ID]; !ok {
				seen[r.ID] = struct{}{}
				runs = append(runs, r)
			}
		}
	}
	return runs
}

func (c *Controller) rebuildPRs(runs []github.Run) {
	pipelines := github.AssemblePRPipelines(c.AllPRs, runs, time.Now(), PostMergeGrace)
	for i := range pipelines {
		if pipelines[i].HasChecks && github.IsActive(pipelines[i].Checks.State) {
			usual := estimate.ComputeSpread(estimate.LikeBuilds(c.AllBuilds, pipelines[i].Checks, 16))
			if usual.Known() {
				pipelines[i].Checks.Usual = usual.Typical
			}
		}
		if pipelines[i].HasPostMerge && github.IsActive(pipelines[i].PostMerge.State) {
			usual := estimate.ComputeSpread(estimate.LikeBuilds(c.AllBuilds, pipelines[i].PostMerge, 16))
			if usual.Known() {
				pipelines[i].PostMerge.Usual = usual.Typical
			}
		}
	}
	c.AllPRPipelines = pipelines

	// Auto-handoff when selected PR transitions from open -> merged, and notify on post-merge finish.
	for _, p := range c.AllPRPipelines {
		num := p.PR.Number
		if wasMerged, seen := c.prevPRMerged[num]; seen && !wasMerged && p.PR.Merged {
			if num == c.SelectedPR && c.View == ViewPRs {
				c.PRStage = github.StagePostMerge
				c.prStagePinned = false
				c.clearJob()
			}
		}
		if prevState, seen := c.prevPostMerge[num]; seen && github.IsActive(prevState) && p.HasPostMerge &&
			!github.IsActive(p.PostMerge.State) && p.PostMerge.State != "skipped" {
			if !c.opts.Demo && !c.opts.NoNotify && c.opts.OnFinished != nil {
				b := p.PostMerge
				b.Title = fmt.Sprintf("PR #%d post-merge: %s", num, p.PR.Title)
				c.opts.OnFinished(b)
			}
		}
		c.prevPRMerged[num] = p.PR.Merged
		if p.HasPostMerge {
			c.prevPostMerge[num] = p.PostMerge.State
		} else {
			c.prevPostMerge[num] = ""
		}
	}
}

func prIsActive(p github.PRPipeline) bool {
	if p.WaitingPostMerge {
		return true
	}
	if p.HasChecks && github.IsActive(p.Checks.State) {
		return true
	}
	if p.HasPostMerge && github.IsActive(p.PostMerge.State) {
		return true
	}
	return false
}

func (c *Controller) filterPRs() {
	c.PRPipelines = c.PRPipelines[:0]
	for _, p := range c.AllPRPipelines {
		if c.PROpenOnly {
			activePost := p.PR.Merged && ((p.HasPostMerge && github.IsActive(p.PostMerge.State)) || p.WaitingPostMerge)
			if p.PR.State == "closed" && !activePost {
				continue
			}
		}
		if c.PRMineOnly && c.CurrentUser != "" && p.PR.Author != c.CurrentUser {
			continue
		}
		if c.PRRunningOnly && !prIsActive(p) && p.PR.Number != c.SelectedPR {
			continue
		}
		c.PRPipelines = append(c.PRPipelines, p)
	}

	sel := c.SelectedPR
	if c.wantPR > 0 {
		for _, p := range c.PRPipelines {
			if p.PR.Number == c.wantPR {
				sel = p.PR.Number
				c.wantPR = 0
				break
			}
		}
	}

	found := false
	for _, p := range c.PRPipelines {
		if p.PR.Number == sel {
			found = true
			break
		}
	}
	if !found {
		if len(c.PRPipelines) > 0 {
			sel = c.PRPipelines[0].PR.Number
		} else {
			sel = 0
		}
	}
	if sel != c.SelectedPR {
		c.SelectedPR = sel
		c.prStagePinned = false
		c.pickDefaultPRStage()
		c.clearJob()
	} else if !c.prStagePinned {
		c.pickDefaultPRStage()
	}
	if c.View == ViewPRs {
		c.rebuildJobs()
	}
}

func (c *Controller) pickDefaultPRStage() {
	p, ok := c.SelectedPRPipeline()
	if !ok {
		c.PRStage = github.StageChecks
		return
	}
	if p.PR.Merged && (p.HasPostMerge || p.WaitingPostMerge) {
		c.PRStage = github.StagePostMerge
		return
	}
	c.PRStage = github.StageChecks
}

// SelectedPRIndex returns the index of SelectedPR in PRPipelines, or -1 if absent.
func (c *Controller) SelectedPRIndex() int {
	for i, p := range c.PRPipelines {
		if p.PR.Number == c.SelectedPR {
			return i
		}
	}
	return -1
}

// SelectedPRPipeline returns the currently selected PRPipeline.
func (c *Controller) SelectedPRPipeline() (github.PRPipeline, bool) {
	idx := c.SelectedPRIndex()
	if idx < 0 {
		return github.PRPipeline{}, false
	}
	return c.PRPipelines[idx], true
}

// PRActiveCount returns how many PRs currently have active checks or post-merge tracking.
func (c *Controller) PRActiveCount() int {
	n := 0
	for _, p := range c.AllPRPipelines {
		if prIsActive(p) {
			n++
		}
	}
	return n
}

// HasWaitingPostMerge reports whether any PR is inside the post-merge dispatch grace window.
func (c *Controller) HasWaitingPostMerge() bool {
	for _, p := range c.AllPRPipelines {
		if p.WaitingPostMerge {
			return true
		}
	}
	return false
}

// ToggleView switches between ViewPRs and ViewBuilds.
func (c *Controller) ToggleView() tea.Cmd {
	if c.View == ViewPRs {
		c.View = ViewBuilds
	} else {
		c.View = ViewPRs
	}
	c.clearJob()
	c.rebuildJobs()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchJobs())
}

// SelectPR selects a pull request by number and loads its active stage jobs/logs.
func (c *Controller) SelectPR(number int) tea.Cmd {
	if number == c.SelectedPR {
		return nil
	}
	found := false
	for _, p := range c.AllPRPipelines {
		if p.PR.Number == number {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	c.SelectedPR = number
	c.prStagePinned = false
	c.pickDefaultPRStage()
	c.clearJob()
	c.rebuildJobs()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchJobs())
}

// MovePR moves the selected PR by delta.
func (c *Controller) MovePR(delta int) tea.Cmd {
	if len(c.PRPipelines) == 0 {
		return nil
	}
	idx := clampInt(c.SelectedPRIndex()+delta, 0, len(c.PRPipelines)-1)
	return c.SelectPR(c.PRPipelines[idx].PR.Number)
}

// SelectPRStage switches the active PR stage between PR Checks and Post-Merge.
func (c *Controller) SelectPRStage(stage string) tea.Cmd {
	if stage != github.StageChecks && stage != github.StagePostMerge {
		return nil
	}
	c.prStagePinned = true
	if c.PRStage == stage {
		return nil
	}
	c.PRStage = stage
	c.clearJob()
	c.rebuildJobs()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchJobs())
}

// TogglePRStage flips between PR Checks and Post-Merge stages.
func (c *Controller) TogglePRStage() tea.Cmd {
	if c.PRStage == github.StageChecks {
		return c.SelectPRStage(github.StagePostMerge)
	}
	return c.SelectPRStage(github.StageChecks)
}

// TogglePROpen toggles filtering to open (or actively deploying) PRs.
func (c *Controller) TogglePROpen() tea.Cmd {
	c.PROpenOnly = !c.PROpenOnly
	c.filterPRs()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchJobs())
}

// TogglePRMine toggles filtering to PRs authored by the authenticated user.
func (c *Controller) TogglePRMine() tea.Cmd {
	c.PRMineOnly = !c.PRMineOnly
	var cmd tea.Cmd
	if c.PRMineOnly && !c.userFetched {
		cmd = c.fetchCurrentUser()
	}
	c.filterPRs()
	return tea.Batch(cmd, c.fetchPRMissingRuns(), c.fetchJobs())
}

// TogglePRRunning toggles filtering to active PRs only.
func (c *Controller) TogglePRRunning() tea.Cmd {
	c.PRRunningOnly = !c.PRRunningOnly
	if c.PRRunningOnly {
		if p, ok := c.SelectedPRPipeline(); !ok || !prIsActive(p) {
			c.SelectedPR = 0
		}
	}
	c.filterPRs()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchJobs())
}

func (c *Controller) fetchPullRequests() tea.Cmd {
	if c.fetchingPRs || c.Repo == "" {
		return nil
	}
	c.fetchingPRs = true
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/pulls?state=all&sort=updated&direction=desc&per_page=30", repo)
	etag, cachedBody := c.cachedFor(path)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, path, etag)
		if err != nil {
			return prsMsg{repo: repo, path: path, err: err}
		}
		body := resp.Body
		if resp.NotModified {
			body = cachedBody
		}
		prs, parseErr := github.ParsePullRequests(body)
		if parseErr != nil {
			return prsMsg{repo: repo, path: path, err: parseErr}
		}
		return prsMsg{repo: repo, path: path, resp: resp, prs: prs}
	}
}

func (c *Controller) fetchCurrentUser() tea.Cmd {
	if c.userFetched {
		return nil
	}
	c.userFetched = true
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, "user", "")
		if err != nil {
			return currentUserMsg{}
		}
		return currentUserMsg{login: github.ParseUserLogin(resp.Body)}
	}
}

func (c *Controller) fetchPRMissingRuns() tea.Cmd {
	if c.View != ViewPRs || c.Repo == "" {
		return nil
	}
	p, ok := c.SelectedPRPipeline()
	if !ok {
		return nil
	}
	var cmds []tea.Cmd
	fetchSHA := func(sha string) {
		if sha == "" || c.prShaFetched[sha] {
			return
		}
		c.prShaFetched[sha] = true
		repo := c.Repo
		path := fmt.Sprintf("repos/%s/actions/runs?per_page=100&head_sha=%s", repo, sha)
		etag, cachedBody := c.cachedFor(path)
		c.inFlight++
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			resp, err := c.client.Get(ctx, path, etag)
			if err != nil {
				return prShaRunsMsg{repo: repo, sha: sha, path: path, err: err}
			}
			body := resp.Body
			if resp.NotModified {
				body = cachedBody
			}
			runs, parseErr := github.ParseRuns(body)
			if parseErr != nil {
				return prShaRunsMsg{repo: repo, sha: sha, path: path, err: parseErr}
			}
			return prShaRunsMsg{repo: repo, sha: sha, path: path, resp: resp, runs: runs}
		})
	}
	if !p.HasChecks {
		fetchSHA(p.PR.HeadSHA)
	}
	if p.PR.Merged && !p.HasPostMerge && !p.WaitingPostMerge {
		fetchSHA(p.PR.MergeCommitSHA)
	}
	return tea.Batch(cmds...)
}
