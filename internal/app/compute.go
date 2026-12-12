package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/compare"
	"github.com/x3x5g63/gh-ship/internal/estimate"
	"github.com/x3x5g63/gh-ship/internal/failures"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func jobKey(job github.Job, run github.Run) string {
	wf := job.RawWorkflow
	if wf == "" {
		wf = run.Workflow
	}
	return wf + "/" + job.Name
}

func offsetSeconds(iso string, originMs int64) float64 {
	at := github.Ms(iso)
	if at == 0 || originMs == 0 {
		return -1
	}
	return max(0.0, float64(at-originMs)/1000.0)
}

func (c *Controller) applyRuns(runs []github.Run) {
	before := slices.Clone(c.AllBuilds)
	c.listRuns = runs
	c.LastUpdated = time.Now()
	c.rebuild()
	if len(before) > 0 && !c.opts.Demo && !c.opts.NoNotify && c.opts.OnFinished != nil {
		for _, b := range github.FinishedBuilds(before, c.AllBuilds) {
			c.opts.OnFinished(b)
		}
	}
}

func (c *Controller) rebuild() {
	runs := c.allMergedRuns()

	c.AllBuilds = github.RollupBuilds(runs)
	for i := range c.AllBuilds {
		if !github.IsActive(c.AllBuilds[i].State) {
			continue
		}
		usual := estimate.ComputeSpread(estimate.LikeBuilds(c.AllBuilds, c.AllBuilds[i], 16))
		if usual.Known() {
			c.AllBuilds[i].Usual = usual.Typical
		}
	}
	c.rebuildPRs(runs)
	c.filterBuilds()
	c.filterPRs()
}

func (c *Controller) filterBuilds() {
	c.Builds = c.Builds[:0]
	mainOnly := c.MainOnly()
	for _, b := range c.AllBuilds {
		if !c.ShowSkipped && b.State == "skipped" {
			continue
		}
		if c.BranchFilter != "" && b.Branch != c.BranchFilter {
			continue
		}
		if mainOnly && !b.IsBuild {
			continue
		}
		if c.RunningOnly && !github.IsActive(b.State) && b.Key != c.SelectedKey {
			continue
		}
		c.Builds = append(c.Builds, b)
	}

	key := c.SelectedKey
	if c.wantCommit != "" {
		for _, b := range c.Builds {
			if strings.HasPrefix(strings.ToLower(b.FullSHA), c.wantCommit) {
				key = b.Key
				c.wantCommit = ""
				break
			}
		}
	}
	found := false
	for _, b := range c.Builds {
		if b.Key == key {
			found = true
			break
		}
	}
	if !found {
		if len(c.Builds) > 0 {
			key = c.Builds[0].Key
		} else {
			key = ""
		}
	}
	if key != c.SelectedKey {
		c.SelectedKey = key
		if c.View == ViewRuns {
			c.clearJob()
		}
	}
	if c.View == ViewRuns {
		c.rebuildJobs()
	}
}

func (c *Controller) clearJob() {
	c.SelectedJobID = 0
	c.jobPinned = false
	c.SelectedStep = -1
	c.logJobID = 0
	c.logFinal = false
	c.clearLogContent()
	c.Failures = nil
	c.setLogStatus("", "")
	c.LogResetSeq++
}

func (c *Controller) clearLogContent() {
	c.LogLines = nil
	c.StepStarts = nil
	c.StepHeadings = make(map[int]string)
	c.LineMarks = make(map[int]LineMark)
}

func (c *Controller) earlierBuilds(like []github.Build) []estimate.Earlier {
	var out []estimate.Earlier
	taken := 0
	for _, b := range like {
		if b.State != "success" {
			continue
		}
		taken++
		if taken > EarlierBuildsLimit {
			break
		}
		originMs := github.Ms(b.StartedAt)
		earlier := make(estimate.Earlier)
		whole := true
		for _, run := range b.Runs {
			if run.State == "skipped" {
				continue
			}
			kept, ok := c.jobsOfRun[run.ID]
			if !ok || !kept.final {
				whole = false
				break
			}
			for _, job := range kept.jobs {
				k := jobKey(job, run)
				earlier[k] = estimate.Job{
					Key:   k,
					State: job.State,
					Start: offsetSeconds(job.StartedAt, originMs),
					End:   offsetSeconds(job.CompletedAt, originMs),
				}
			}
		}
		if whole && len(earlier) > 0 {
			out = append(out, earlier)
		}
	}
	return out
}

func (c *Controller) usualSteps(key string) map[string]float64 {
	samples := make(map[string][]float64)
	taken := 0
	for _, b := range c.Like {
		if b.State != "success" {
			continue
		}
		taken++
		if taken > EarlierBuildsLimit {
			break
		}
		for _, run := range b.Runs {
			kept := c.jobsOfRun[run.ID]
			for _, job := range kept.jobs {
				if jobKey(job, run) != key {
					continue
				}
				for _, step := range job.Steps {
					if step.State == "success" {
						samples[step.Name] = append(samples[step.Name], float64(github.SecondsBetween(step.StartedAt, step.CompletedAt)))
					}
				}
			}
		}
	}
	usual := make(map[string]float64, len(samples))
	for name, vals := range samples {
		usual[name] = estimate.Quantile(vals, 0.5)
	}
	return usual
}

func (c *Controller) rebuildJobs() {
	build, ok := c.SelectedBuild()
	if !ok {
		c.Like = nil
		c.History = nil
		c.RealJobs = nil
		c.Jobs = nil
		c.Previous = PreviousSummary{}
		c.Estimate = EstimateSummary{}
		c.annotateLog()
		return
	}

	originMs := github.Ms(build.StartedAt)
	several := len(build.Workflows) > 1
	c.Like = estimate.LikeBuilds(c.AllBuilds, build, 16)

	history := make([]HistoryPoint, 0, len(c.Like)+1)
	for i := len(c.Like) - 1; i >= 0; i-- {
		e := c.Like[i]
		history = append(history, HistoryPoint{
			Key:     e.Key,
			Seconds: e.Seconds,
			State:   e.State,
			Title:   e.Title,
			SHA:     e.SHA,
		})
	}
	history = append(history, HistoryPoint{
		Key:     build.Key,
		Seconds: build.Seconds,
		State:   build.State,
		Title:   build.Title,
		SHA:     build.SHA,
		Current: true,
	})
	c.History = history

	c.RealJobs = c.RealJobs[:0]
	for _, run := range build.Runs {
		kept := c.jobsOfRun[run.ID]
		for _, job := range kept.jobs {
			started := job.State != "queued" && job.State != "skipped"
			j := job
			j.Key = jobKey(job, run)
			if several {
				j.Workflow = run.Workflow
			} else {
				j.Workflow = ""
			}
			j.RunID = run.ID
			if started {
				j.Start = offsetSeconds(job.StartedAt, originMs)
				j.End = offsetSeconds(job.CompletedAt, originMs)
			} else {
				j.Start = -1
				j.End = -1
			}
			j.Expected = false
			c.RealJobs = append(c.RealJobs, j)
		}
	}

	slices.SortStableFunc(c.RealJobs, func(a, b github.Job) int {
		x, y := a.Start, b.Start
		if x < 0 {
			x = 1e12
		}
		if y < 0 {
			y = 1e12
		}
		return cmp.Compare(x, y)
	})

	c.computePrevious()
	c.ComputeEstimate()

	jobs := slices.Clone(c.RealJobs)
	var phantom int64
	for _, key := range c.Estimate.ExpectedJobs {
		phantom--
		wf, name, _ := strings.Cut(key, "/")
		if !several {
			wf = ""
		}
		jobs = append(jobs, github.Job{
			ID:       phantom,
			Key:      key,
			Name:     name,
			Workflow: wf,
			State:    "pending",
			Expected: true,
			Start:    -1,
			End:      -1,
		})
	}
	c.Jobs = jobs
	c.pickJob()
	c.annotateLog()
}

func (c *Controller) computePrevious() {
	build, ok := c.SelectedBuild()
	if !ok {
		c.Previous = PreviousSummary{}
		return
	}
	before, hasBefore := compare.Previous(c.AllBuilds, build, c.BaseBranch())
	if !hasBefore {
		c.Previous = PreviousSummary{}
		return
	}

	originMs := github.Ms(build.StartedAt)
	thenOriginMs := github.Ms(before.StartedAt)
	active := github.IsActive(build.State)
	elapsed := max(0.0, float64(time.Now().UnixMilli()-originMs)/1000.0)

	nowJobs := make([]estimate.Job, 0, len(c.RealJobs))
	for _, j := range c.RealJobs {
		end := j.End
		if j.State == "running" {
			end = elapsed
		}
		nowJobs = append(nowJobs, estimate.Job{
			Key:   j.Key,
			State: j.State,
			Start: j.Start,
			End:   end,
		})
	}

	var thenJobs []estimate.Job
	ready := true
	for _, run := range before.Runs {
		if run.State == "skipped" {
			continue
		}
		kept, exists := c.jobsOfRun[run.ID]
		ready = ready && exists && kept.final
		for _, j := range kept.jobs {
			thenJobs = append(thenJobs, estimate.Job{
				Key:   jobKey(j, run),
				State: j.State,
				Start: offsetSeconds(j.StartedAt, thenOriginMs),
				End:   offsetSeconds(j.CompletedAt, thenOriginMs),
			})
		}
	}

	var rows []compare.Row
	if ready {
		rows = compare.Jobs(nowJobs, thenJobs, !active)
	}
	perJob := make(map[string]compare.Row, len(rows))
	reach := 0.0
	for _, r := range rows {
		perJob[r.Key] = r
		reach = max(reach, r.ThenEnd)
	}

	delta := 0.0
	notable := false
	if !active {
		delta = float64(build.Seconds - before.Seconds)
		notable = compare.Notable(float64(build.Seconds), float64(before.Seconds))
	}
	c.Previous = PreviousSummary{
		Present:   true,
		Key:       before.Key,
		Title:     before.Title,
		SHA:       before.SHA,
		Branch:    before.Branch,
		State:     before.State,
		Seconds:   before.Seconds,
		StartedAt: before.StartedAt,
		Ready:     ready,
		Jobs:      perJob,
		Reach:     reach,
		Notes:     compare.Notes(rows),
		Delta:     delta,
		Notable:   notable,
	}
}

// ComputeEstimate refreshes the build forecast against the current wall clock.
func (c *Controller) ComputeEstimate() {
	build, ok := c.SelectedBuild()
	if !ok {
		c.Estimate = EstimateSummary{}
		return
	}
	usual := estimate.ComputeSpread(c.Like)
	active := github.IsActive(build.State)
	originMs := github.Ms(build.StartedAt)
	elapsed := float64(build.Seconds)
	if active {
		elapsed = max(0.0, float64(time.Now().UnixMilli()-originMs)/1000.0)
	}

	sum := EstimateSummary{
		Active:       active,
		Elapsed:      elapsed,
		UsualKnown:   usual.Known(),
		UsualSamples: usual.Samples,
		UsualLow:     usual.Low,
		Usual:        usual.Typical,
		UsualHigh:    usual.High,
		Jobs:         make(map[string]estimate.JobForecast),
	}

	axis := elapsed
	for _, j := range c.RealJobs {
		axis = max(axis, j.End)
	}
	axis = max(axis, min(c.Previous.Reach, axis*2.5))

	if active {
		nowJobs := make([]estimate.Job, 0, len(c.RealJobs))
		for _, j := range c.RealJobs {
			nowJobs = append(nowJobs, estimate.Job{
				Key:   j.Key,
				State: j.State,
				Start: j.Start,
				End:   j.End,
			})
		}
		fc := estimate.ComputeForecast(nowJobs, elapsed, usual, c.earlierBuilds(c.Like))
		sum.Known = fc.Known
		sum.Basis = fc.Basis
		sum.Samples = fc.Samples
		sum.Total = fc.Total
		sum.Low = fc.Low
		sum.High = fc.High
		sum.Late = fc.Late
		sum.Over = fc.Over
		rem := max(0.0, fc.Total-elapsed)
		sum.Remaining = rem
		sum.RemainingRounded = estimate.Rounded(rem)
		if fc.Known {
			axis = max(axis, fc.High)
		}
		for _, jf := range fc.Jobs {
			sum.Jobs[jf.Key] = jf
			if jf.Expected {
				sum.ExpectedJobs = append(sum.ExpectedJobs, jf.Key)
			}
			if fc.Basis == "jobs" {
				axis = max(axis, jf.High)
			}
		}
	} else {
		sum.Total = elapsed
	}
	sum.Axis = max(axis, 1.0)
	c.Estimate = sum
}

func (c *Controller) pickJob() {
	if c.jobPinned {
		if _, ok := c.SelectedJob(); ok {
			return
		}
	}
	var id int64
	for _, j := range c.RealJobs {
		if j.State == "failure" {
			id = j.ID
			break
		}
	}
	if id == 0 {
		for _, j := range c.RealJobs {
			if j.State == "running" {
				id = j.ID
				break
			}
		}
	}
	if id == 0 {
		for _, j := range c.RealJobs {
			if len(j.Steps) > 0 && j.State != "skipped" {
				id = j.ID
			}
		}
	}
	if id == 0 && len(c.RealJobs) > 0 {
		id = c.RealJobs[0].ID
	}
	if id != c.SelectedJobID {
		c.SelectedJobID = id
		c.SelectedStep = -1
		c.logJobID = 0
		c.logFinal = false
		c.clearLogContent()
		c.LogResetSeq++
	}
}

func (c *Controller) annotateLog() {
	job, hasJob := c.SelectedJob()
	mine := hasJob && c.logJobID == c.SelectedJobID && c.SelectedJobID != 0
	var starts []int
	if mine {
		starts = github.MapSteps(job.Steps, c.LogLines)
	} else {
		starts = make([]int, len(job.Steps))
		for i := range starts {
			starts[i] = -1
		}
	}
	c.StepStarts = starts
	c.StepHeadings = make(map[int]string)
	for i, s := range starts {
		if s >= 0 && i < len(job.Steps) {
			c.StepHeadings[s] = job.Steps[i].Name
		}
	}

	var usual map[string]float64
	if hasJob {
		usual = c.usualSteps(job.Key)
	}

	outSteps := make([]github.Step, 0, len(job.Steps))
	failedStep := -1
	for i, step := range job.Steps {
		s := step
		if i < len(starts) {
			s.Line = starts[i]
		} else {
			s.Line = -1
		}
		s.Pending = mine && github.IsActive(s.State) && s.Name == c.LogPending
		if github.IsActive(s.State) || s.State == "skipped" {
			s.Seconds = 0
		} else {
			s.Seconds = github.SecondsBetween(s.StartedAt, s.CompletedAt)
		}
		if u, ok := usual[s.Name]; ok {
			s.Usual = u
		} else {
			s.Usual = -1
		}
		if s.State == "failure" && failedStep < 0 {
			failedStep = i
		}
		outSteps = append(outSteps, s)
	}
	c.Steps = outSteps

	var found []failures.Failure
	if mine && job.State != "success" && job.State != "skipped" {
		if failedStep >= 0 && failedStep < len(starts) && starts[failedStep] >= 0 {
			found = failures.Find(c.LogLines, starts[failedStep], c.StepEnd(failedStep))
		} else {
			found = failures.Find(c.LogLines, 0, -1)
		}
	}
	c.Failures = found
	marks := make(map[int]LineMark)
	for _, f := range found {
		for line := f.First; line <= f.Last; line++ {
			if _, exists := marks[line]; !exists {
				marks[line] = MarkInFailure
			}
		}
		marks[f.Line] = MarkFailureLine
	}
	c.LineMarks = marks
}

func (c *Controller) showStepLogs(jobID int64) {
	if jobID != c.SelectedJobID || (c.logJobID == jobID && c.logFinal) {
		return
	}
	job, ok := c.SelectedJob()
	if !ok || !github.IsActive(job.State) {
		return
	}
	cache := c.stepLogs[jobID]
	if cache == nil {
		return
	}
	if len(cache.inFlight) > 0 {
		if c.logJobID != jobID {
			c.setLogStatus("Loading log…", "")
		}
		return
	}

	var lines []github.LogLine
	pending := ""
	for _, step := range job.Steps {
		if step.State == "skipped" {
			continue
		}
		if stepLines, exists := cache.lines[step.Number]; exists {
			lines = append(lines, stepLines...)
			continue
		}
		if !github.IsActive(step.State) && cache.misses[step.Number] >= MaxStepMisses {
			continue
		}
		if github.IsActive(step.State) {
			pending = step.Name
		}
		break
	}
	if len(lines) > 0 {
		c.applyLines(jobID, lines, false)
	}
	status := ""
	if len(lines) == 0 && pending == "" && c.logJobID != jobID {
		status = "Loading log…"
	}
	c.setLogStatus(status, pending)
}

func (c *Controller) applyLines(jobID int64, lines []github.LogLine, final bool) {
	if jobID != c.SelectedJobID {
		return
	}
	reset := c.logJobID != jobID
	c.logJobID = jobID
	c.logFinal = final
	c.LogLines = lines
	pending := c.LogPending
	if final {
		pending = ""
	}
	c.setLogStatus("", pending)
	c.annotateLog()
	if reset {
		c.LogResetSeq++
	}
}

func (c *Controller) setLogStatus(status, pending string) {
	moved := pending != c.LogPending
	c.LogStatus = status
	c.LogPending = pending
	if moved {
		c.annotateLog()
	}
}

func (c *Controller) setRepositories(repos []github.Repository) {
	sorted := slices.Clone(repos)
	slices.SortStableFunc(sorted, func(a, b github.Repository) int {
		if a.Archived == b.Archived {
			return 0
		}
		if !a.Archived && b.Archived {
			return -1
		}
		return 1
	})
	c.Repositories = sorted
}

// --- User Actions ---

// SelectBuild selects a build by key and fetches its jobs/logs.
func (c *Controller) SelectBuild(key string) tea.Cmd {
	if key == c.SelectedKey {
		return nil
	}
	if _, ok := c.buildByKey(key); !ok {
		return nil
	}
	c.cameFromKey = ""
	c.SelectedKey = key
	c.clearJob()
	c.rebuildJobs()
	return c.fetchJobs()
}

// SelectJob selects and pins a job by ID and fetches its log.
func (c *Controller) SelectJob(id int64) tea.Cmd {
	if id <= 0 {
		return nil
	}
	c.jobPinned = true
	if id == c.SelectedJobID {
		return nil
	}
	c.SelectedJobID = id
	c.SelectedStep = -1
	c.logJobID = 0
	c.logFinal = false
	c.clearLogContent()
	c.Failures = nil
	c.LogResetSeq++
	c.annotateLog()
	return c.fetchLog()
}

// SelectStep marks the active step index (-1 clears manual selection).
func (c *Controller) SelectStep(index int) {
	c.SelectedStep = index
}

// MoveBuild moves the build selection by delta.
func (c *Controller) MoveBuild(delta int) tea.Cmd {
	if len(c.Builds) == 0 {
		return nil
	}
	idx := clampInt(c.SelectedIndex()+delta, 0, len(c.Builds)-1)
	return c.SelectBuild(c.Builds[idx].Key)
}

// MoveJob cycles through non-skipped real jobs by delta.
func (c *Controller) MoveJob(delta int) tea.Cmd {
	var ids []int64
	for _, j := range c.RealJobs {
		if j.State != "skipped" {
			ids = append(ids, j.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	idx := max(0, slices.Index(ids, c.SelectedJobID))
	next := (idx + delta + len(ids)) % len(ids)
	return c.SelectJob(ids[next])
}

// MoveStep finds the next reachable step from `from` in direction `delta` and selects it.
func (c *Controller) MoveStep(from, delta int) int {
	for i := from + delta; i >= 0 && i < len(c.Steps); i += delta {
		if c.Steps[i].Line >= 0 || c.Steps[i].Pending {
			c.SelectedStep = i
			return i
		}
	}
	return -1
}

// SelectPrevious jumps to the previous main build compared against the current build.
func (c *Controller) SelectPrevious() tea.Cmd {
	if !c.Previous.Present || c.Previous.Key == "" {
		return nil
	}
	if c.BranchFilter != "" && c.Previous.Branch != c.BranchFilter {
		c.BranchFilter = ""
		c.filterBuilds()
	}
	from := c.cameFromKey
	if from == "" {
		from = c.SelectedKey
	}
	cmd := c.SelectBuild(c.Previous.Key)
	c.cameFromKey = from
	return cmd
}

// SelectCameFrom returns to the build from which SelectPrevious was initiated.
func (c *Controller) SelectCameFrom() tea.Cmd {
	if c.cameFromKey == "" {
		return nil
	}
	b, ok := c.buildByKey(c.cameFromKey)
	if !ok {
		return nil
	}
	if c.BranchFilter != "" && b.Branch != c.BranchFilter {
		c.BranchFilter = ""
		c.filterBuilds()
	}
	return c.SelectBuild(c.cameFromKey)
}

// Show switches to a new repository (and optional commit sha).
func (c *Controller) Show(asked, sha string) tea.Cmd {
	repo := strings.TrimSpace(asked)
	if repo == "" {
		return nil
	}
	if !validRepoRe.MatchString(repo) {
		c.Error = fmt.Sprintf("%q isn't a repository; pass it as owner/name.", repo)
		return nil
	}
	if repo != c.Repo {
		c.Repo = repo
		c.listRuns = nil
		c.extraRuns = nil
		c.AllBuilds = nil
		c.Builds = nil
		c.jobsOfRun = make(map[int64]keptJobs)
		c.stepLogs = make(map[int64]*stepLogCache)
		c.AllPRs = nil
		c.AllPRPipelines = nil
		c.PRPipelines = nil
		c.SelectedPR = 0
		c.PRStage = github.StageChecks
		c.prStagePinned = false
		c.prExtraRuns = make(map[string][]github.Run)
		c.prShaFetched = make(map[string]bool)
		c.prFiles = make(map[int]cachedPRFiles)
		c.prFilesLoadingKey = ""
		c.prDetails = make(map[int]cachedPRDetail)
		c.prDetailLoadingKey = ""
		c.prComments = make(map[int][]github.PRComment)
		c.PRFilesLoading = false
		c.PRFilesError = ""
		c.PRDetailLoading = false
		c.PRDetailError = ""
		c.PRMutating = false
		c.CleanupConflictSession()
		c.MergePolicy = github.RepoMergePolicy{}
		c.prevPRMerged = make(map[int]bool)
		c.DefaultBranch = ""
		c.defaultBranchOf = ""
		c.etags = make(map[string]github.Response)
		c.BranchFilter = ""
		c.SelectedKey = ""
		c.clearJob()
		c.commitFetched = ""
		c.LastUpdated = time.Time{}
		c.Error = ""
	}
	if validShaRe.MatchString(sha) {
		c.wantCommit = strings.ToLower(sha)
		c.BranchFilter = ""
	} else {
		c.wantCommit = ""
	}
	c.filterBuilds()
	if c.fetchingRuns {
		return nil
	}
	return c.Refresh()
}

// ToggleBranch filters builds to the currently selected build's branch, or clears the filter.
func (c *Controller) ToggleBranch() tea.Cmd {
	if c.BranchFilter != "" {
		c.BranchFilter = ""
	} else if b, ok := c.SelectedBuild(); ok {
		c.BranchFilter = b.Branch
	}
	c.filterBuilds()
	return c.fetchJobs()
}

// ToggleMain filters builds to the default branch, or clears the filter.
func (c *Controller) ToggleMain() tea.Cmd {
	if c.MainOnly() {
		c.BranchFilter = ""
	} else {
		c.BranchFilter = c.BaseBranch()
	}
	c.filterBuilds()
	return c.fetchJobs()
}

// ToggleRunning toggles filtering to active builds only.
func (c *Controller) ToggleRunning() tea.Cmd {
	c.RunningOnly = !c.RunningOnly
	if c.RunningOnly {
		if b, ok := c.SelectedBuild(); !ok || !github.IsActive(b.State) {
			c.SelectedKey = ""
		}
	}
	c.filterBuilds()
	return c.fetchJobs()
}

// ToggleSkipped toggles showing builds in which every run was skipped.
func (c *Controller) ToggleSkipped() tea.Cmd {
	c.ShowSkipped = !c.ShowSkipped
	c.filterBuilds()
	return c.fetchJobs()
}

// StepAt returns the index of the step owning log line `row`, or -1.
func (c *Controller) StepAt(row int) int {
	found := -1
	for i, start := range c.StepStarts {
		if start >= 0 && start <= row {
			found = i
		}
	}
	return found
}

// StepEnd returns the last log line index belonging to stepIndex.
func (c *Controller) StepEnd(stepIndex int) int {
	for i := stepIndex + 1; i < len(c.StepStarts); i++ {
		if c.StepStarts[i] >= 0 {
			return c.StepStarts[i] - 1
		}
	}
	return len(c.LogLines) - 1
}

// ShareURL returns the GitHub URL for the selected PR (in prs view) or job/run (in runs view).
func (c *Controller) ShareURL() string {
	if c.View == ViewPRs {
		if p, ok := c.SelectedPRPipeline(); ok {
			return p.PR.URL
		}
		return ""
	}
	job, hasJob := c.SelectedJob()
	build, hasBuild := c.SelectedBuild()
	var run *github.Run
	if hasBuild {
		for i := range build.Runs {
			r := build.Runs[i]
			if run == nil || (hasJob && r.ID == job.RunID) {
				cp := r
				run = &cp
			}
		}
	}
	if !hasJob && hasBuild {
		run = &github.Run{URL: build.URL}
	}
	var jobPtr *github.Job
	if hasJob && !job.Expected {
		cp := job
		jobPtr = &cp
	}
	if u := github.ShareURL(c.Repo, jobPtr, run); u != "" {
		return u
	}
	return ""
}

// OpenURL returns the GitHub URL anchored to the currently selected step if any.
func (c *Controller) OpenURL() string {
	url := c.ShareURL()
	if url == "" || c.View == ViewPRs {
		return url
	}
	if _, ok := c.SelectedJob(); ok && c.SelectedStep >= 0 && c.SelectedStep < len(c.Steps) {
		num := c.Steps[c.SelectedStep].Number
		if num > 0 {
			url = fmt.Sprintf("%s#step:%d:1", url, num)
		}
	}
	return url
}

// FailureReport formats a concise failure summary + link + excerpt ready for coding agents.
func (c *Controller) FailureReport() string {
	if len(c.Failures) == 0 {
		return ""
	}
	job, _ := c.SelectedJob()
	build, _ := c.SelectedBuild()
	failedStep := ""
	for _, s := range c.Steps {
		if s.State == "failure" {
			failedStep = s.Name
			break
		}
	}
	stepClause := ""
	if failedStep != "" {
		stepClause = fmt.Sprintf(", step %q", failedStep)
	}
	out := []string{
		fmt.Sprintf("CI failed in %s: job %q%s, on %s at %s.", c.Repo, job.Name, stepClause, build.Branch, build.SHA),
		c.ShareURL(),
		"",
	}
	for _, f := range c.Failures {
		if f.Location != "" {
			out = append(out, fmt.Sprintf("- %s  %s", f.Location, f.Title))
		}
	}
	if out[len(out)-1] != "" {
		out = append(out, "")
	}
	out = append(out, failures.Excerpt(c.LogLines, c.Failures, 200))
	return strings.Join(out, "\n")
}

// FullLogText returns the plain text of the currently loaded log.
func (c *Controller) FullLogText() string {
	var sb strings.Builder
	for i, line := range c.LogLines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(line.Text)
	}
	return sb.String()
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
