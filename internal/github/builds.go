package github

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

func isBuildEvent(event string) bool {
	switch event {
	case "push", "pull_request", "pull_request_target", "workflow_dispatch", "merge_group":
		return true
	default:
		return false
	}
}

func rollUp(runs []Run) (state string, failing bool) {
	var running, queued, failed, cancelled, done, counted int
	for _, r := range runs {
		if r.State == "skipped" {
			continue
		}
		counted++
		switch r.State {
		case "running":
			running++
		case "queued":
			queued++
		case "failure":
			failed++
		case "cancelled":
			cancelled++
		}
		if !IsActive(r.State) {
			done++
		}
	}
	failing = failed > 0
	if counted == 0 {
		return "skipped", failing
	}
	if running > 0 || (queued > 0 && done > 0) {
		return "running", failing
	}
	if queued > 0 {
		return "queued", failing
	}
	if failed > 0 {
		return "failure", failing
	}
	if cancelled > 0 {
		return "cancelled", failing
	}
	return "success", failing
}

// RollupBuilds groups workflow runs by commit SHA (for build events) or run ID (for scheduled/other runs).
func RollupBuilds(runs []Run) []Build {
	var order []string
	grouped := make(map[string][]Run)
	for _, r := range runs {
		var key string
		if isBuildEvent(r.Event) && r.FullSHA != "" {
			key = r.FullSHA
		} else {
			key = fmt.Sprintf("run:%d", r.ID)
		}
		if _, exists := grouped[key]; !exists {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], r)
	}

	out := make([]Build, 0, len(order))
	for _, key := range order {
		out = append(out, rollupMembers(key, grouped[key]))
	}
	return out
}

func rollupMembers(key string, rawMembers []Run) Build {
	members := slices.Clone(rawMembers)
	// Oldest first so the jobs of a build read in the order they started.
	slices.SortStableFunc(members, func(a, b Run) int {
		return cmp.Compare(Ms(a.StartedAt), Ms(b.StartedAt))
	})
	state, failing := rollUp(members)

	var lead Run
	hasLead := false
	var started, ended string
	var workflows []string
	ids := make([]int64, 0, len(members))
	for _, r := range members {
		ids = append(ids, r.ID)
		if r.State == "skipped" && state != "skipped" {
			continue
		}
		if r.Workflow != "" && !slices.Contains(workflows, r.Workflow) {
			workflows = append(workflows, r.Workflow)
		}
		// Lead run: failed first, then active if lead isn't failed/active, else first.
		if !hasLead ||
			(r.State == "failure" && lead.State != "failure") ||
			(IsActive(r.State) && !IsActive(lead.State) && lead.State != "failure") {
			lead = r
			hasLead = true
		}
		if started == "" || Ms(r.StartedAt) < Ms(started) {
			started = r.StartedAt
		}
		if ended == "" || Ms(r.UpdatedAt) > Ms(ended) {
			ended = r.UpdatedAt
		}
	}

	active := IsActive(state)
	first := members[0]
	endedAt := ""
	seconds := 0
	if !active {
		endedAt = ended
		seconds = SecondsBetween(started, ended)
	}
	return Build{
		Key:       key,
		IsBuild:   !strings.HasPrefix(key, "run:"),
		SHA:       first.SHA,
		FullSHA:   first.FullSHA,
		Title:     lead.Title,
		Branch:    lead.Branch,
		Event:     lead.Event,
		Actor:     lead.Actor,
		URL:       lead.URL,
		State:     state,
		Failing:   failing && active,
		StartedAt: started,
		EndedAt:   endedAt,
		Seconds:   seconds,
		Workflows: workflows,
		RunIDs:    ids,
		Runs:      members,
	}
}

// AssemblePRPipelines associates pull requests with their pre-merge checks and post-merge runs.
func AssemblePRPipelines(prs []PullRequest, runs []Run, now time.Time, postMergeGrace time.Duration) []PRPipeline {
	bySHA := make(map[string][]Run)
	for _, r := range runs {
		if r.FullSHA != "" && isBuildEvent(r.Event) {
			bySHA[r.FullSHA] = append(bySHA[r.FullSHA], r)
		}
	}

	out := make([]PRPipeline, 0, len(prs))
	for _, pr := range prs {
		p := PRPipeline{PR: pr}
		mergedMs := Ms(pr.MergedAt)

		var checkRuns []Run
		var postRuns []Run

		for _, r := range bySHA[pr.HeadSHA] {
			// When a PR is merged, pull_request(closed) workflows start at/after merged_at on HeadSHA.
			if mergedMs > 0 && Ms(r.StartedAt) >= mergedMs {
				postRuns = append(postRuns, r)
			} else {
				checkRuns = append(checkRuns, r)
			}
		}
		if mergedMs > 0 && pr.MergeCommitSHA != "" && pr.MergeCommitSHA != pr.HeadSHA {
			postRuns = append(postRuns, bySHA[pr.MergeCommitSHA]...)
		}

		if len(checkRuns) > 0 {
			b := rollupMembers(fmt.Sprintf("pr:%d:checks", pr.Number), checkRuns)
			b.IsBuild = true
			p.Checks = b
			p.HasChecks = true
		}
		if len(postRuns) > 0 {
			b := rollupMembers(fmt.Sprintf("pr:%d:post", pr.Number), postRuns)
			b.IsBuild = true
			p.PostMerge = b
			p.HasPostMerge = true
		} else if pr.Merged && mergedMs > 0 {
			if mergedTime, ok := ParseTime(pr.MergedAt); ok && now.Sub(mergedTime) < postMergeGrace {
				p.WaitingPostMerge = true
			}
		}
		out = append(out, p)
	}
	return out
}

// FinishedBuilds returns builds that were active in `before` and finished (non-skipped) in `after`.
func FinishedBuilds(before, after []Build) []Build {
	prev := make(map[string]string, len(before))
	for _, b := range before {
		prev[b.Key] = b.State
	}
	var finished []Build
	for _, b := range after {
		oldState, ok := prev[b.Key]
		if ok && IsActive(oldState) && !IsActive(b.State) && b.State != "skipped" {
			finished = append(finished, b)
		}
	}
	return finished
}

type stepKind int

const (
	stepSetUp stepKind = iota
	stepContainers
	stepStopContainers
	stepPre
	stepPost
	stepComplete
	stepUser
)

func classifyStep(name string, first bool) stepKind {
	switch {
	case first || name == "Set up job":
		return stepSetUp
	case name == "Initialize containers":
		return stepContainers
	case name == "Stop containers":
		return stepStopContainers
	case name == "Complete job":
		return stepComplete
	case strings.HasPrefix(name, "Post "):
		return stepPost
	case strings.HasPrefix(name, "Pre "):
		return stepPre
	default:
		return stepUser
	}
}

func marksStep(line LogLine, kind stepKind) bool {
	switch kind {
	case stepUser:
		return line.Kind == KindGroup && strings.HasPrefix(line.Text, "Run ")
	case stepPost:
		return line.Text == "Post job cleanup."
	case stepContainers:
		return line.Kind == KindGroup && line.Text == "Checking docker version"
	case stepStopContainers:
		return strings.HasPrefix(line.Text, "Print service container logs") ||
			strings.HasPrefix(line.Text, "Stop and remove container")
	case stepComplete:
		return line.Text == "Cleaning up orphan processes" || line.Text == "Evaluate and set job outputs"
	case stepPre, stepSetUp:
		return false
	default:
		return false
	}
}

// MapSteps returns the starting log line index for each step, or -1 for unmapped/skipped steps.
func MapSteps(steps []Step, lines []LogLine) []int {
	starts := make([]int, len(steps))
	for i := range starts {
		starts[i] = -1
	}
	const secondMs int64 = 1000
	cursor := 0
	for i := 0; i < len(steps) && cursor < len(lines); i++ {
		step := steps[i]
		if step.State == "skipped" || step.State == "queued" {
			continue
		}
		kind := classifyStep(step.Name, i == 0)
		if kind == stepSetUp {
			starts[i] = 0
			cursor = 1
			continue
		}
		from := Ms(step.StartedAt)
		until := Ms(step.CompletedAt)
		if from == 0 {
			continue
		}
		earliest := from
		latest := int64(math.MaxInt64)
		if until > 0 {
			latest = until + secondMs
		}

		found := -1
		fallback := -1
		for at := cursor; at < len(lines); at++ {
			line := lines[at]
			if line.Ms == 0 {
				continue
			}
			if line.Ms >= latest {
				break
			}
			if line.Ms < earliest {
				continue
			}
			if fallback < 0 && line.Ms >= from {
				fallback = at
			}
			if marksStep(line, kind) {
				found = at
				break
			}
		}
		if found < 0 {
			found = fallback
		}
		if found < 0 {
			continue
		}
		starts[i] = found
		cursor = found + 1
	}
	return starts
}

// ShareURL returns the GitHub web URL for a job (or its run when no job is selected).
func ShareURL(repo string, job *Job, run *Run) string {
	if job != nil && job.URL != "" {
		return job.URL
	}
	var runID, jobID int64
	if job != nil {
		runID = job.RunID
		jobID = job.ID
	}
	if runID == 0 && run != nil {
		runID = run.ID
	}
	if runID > 0 && jobID > 0 {
		return fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", repo, runID, jobID)
	}
	if run != nil && run.URL != "" {
		return run.URL
	}
	if runID > 0 {
		return fmt.Sprintf("https://github.com/%s/actions/runs/%d", repo, runID)
	}
	return ""
}
