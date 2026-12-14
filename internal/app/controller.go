package app

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/x3x5g63/gh-ship/internal/compare"
	"github.com/x3x5g63/gh-ship/internal/estimate"
	"github.com/x3x5g63/gh-ship/internal/failures"
	"github.com/x3x5g63/gh-ship/internal/github"
	"github.com/x3x5g63/gh-ship/internal/gitworktree"
)

const (
	ActivePollInterval = 6 * time.Second
	IdlePollInterval   = 60 * time.Second
	EarlierBuildsLimit = 6
	MaxStepMisses      = 5
)

var (
	validRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
	validShaRe  = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
)

// APIClient is the GitHub REST + GraphQL client interface consumed by Controller.
type APIClient interface {
	Get(ctx context.Context, path, etag string) (github.Response, error)
	Post(ctx context.Context, path string, payload any) (github.Response, error)
	Put(ctx context.Context, path string, payload any) (github.Response, error)
	Delete(ctx context.Context, path string, payload any) (github.Response, error)
	GraphQL(ctx context.Context, query string, variables map[string]any) (github.Response, error)
}

// LineMark highlights failure lines in the log viewer.
type LineMark int

const (
	MarkNone LineMark = iota
	MarkInFailure
	MarkFailureLine
)

// HistoryPoint represents one bar in the earlier builds sparkline.
type HistoryPoint struct {
	Key     string
	Seconds int
	State   string
	Title   string
	SHA     string
	Current bool
}

// PreviousSummary holds the comparison against the previous main build.
type PreviousSummary struct {
	Present   bool
	Key       string
	Title     string
	SHA       string
	Branch    string
	State     string
	Seconds   int
	StartedAt string
	Ready     bool
	Jobs      map[string]compare.Row
	Reach     float64
	Notes     []string
	Delta     float64
	Notable   bool
}

// EstimateSummary holds the UI-ready forecast and timeline axis values.
type EstimateSummary struct {
	Active           bool
	Elapsed          float64
	UsualKnown       bool
	UsualSamples     int
	UsualLow         float64
	Usual            float64
	UsualHigh        float64
	Known            bool
	Basis            string
	Samples          int
	Total            float64
	Low              float64
	High             float64
	Late             bool
	Over             float64
	Remaining        float64
	RemainingRounded int
	Jobs             map[string]estimate.JobForecast
	ExpectedJobs     []string
	Axis             float64
}

type keptJobs struct {
	jobs      []github.Job
	final     bool
	updatedAt string
}

type cachedPRFiles struct {
	headSHA string
	files   []github.PRFile
}

type cachedPRDetail struct {
	updatedAt string
	headSHA   string
	detail    github.PRDetail
}

type stepLogCache struct {
	lines    map[int][]github.LogLine
	inFlight map[int]bool
	misses   map[int]int
	retryAt  map[int]time.Time
}

func newStepLogCache() *stepLogCache {
	return &stepLogCache{
		lines:    make(map[int][]github.LogLine),
		inFlight: make(map[int]bool),
		misses:   make(map[int]int),
		retryAt:  make(map[int]time.Time),
	}
}

// ViewMode selects between the PR lifecycle view (default) and the commit runs view.
type ViewMode string

const (
	ViewPRs  ViewMode = "prs"
	ViewRuns ViewMode = "runs"

	PostMergeGrace = 20 * time.Second
)

// Options configures a Controller instance.
type Options struct {
	Repo        string
	SHA         string
	PR          int
	View        ViewMode
	RepoDir     string
	Worktree    gitworktree.Manager
	Demo        bool
	NoNotify    bool
	DisablePoll bool
	Remember    func(repo string)
	OnFinished  func(build github.Build)
}

// Controller holds all application state and orchestrates async GitHub fetches.
// All mutations happen strictly on the Bubble Tea Update goroutine.
type Controller struct {
	client APIClient
	opts   Options

	View ViewMode

	Repo            string
	DefaultBranch   string
	defaultBranchOf string

	listRuns  []github.Run
	extraRuns []github.Run
	AllBuilds []github.Build
	Builds    []github.Build

	AllPRs         []github.PullRequest
	AllPRPipelines []github.PRPipeline
	PRPipelines    []github.PRPipeline
	MergePolicy    github.RepoMergePolicy
	SelectedPR     int
	PRStage        string
	prStagePinned  bool
	wantPR         int
	CurrentUser    string
	userFetched    bool

	prFiles            map[int]cachedPRFiles
	prFilesLoadingKey  string
	prDetails          map[int]cachedPRDetail
	prDetailLoadingKey string
	prComments         map[int][]github.PRComment
	PRFilesLoading     bool
	PRFilesError       string
	PRDetailLoading    bool
	PRDetailError      string
	PRMutating         bool
	RepoMeta           github.RepoMetadata
	RepoMetaLoading    bool
	RepoMetaError      string
	repoMetaOf         string
	Rerunning          bool
	ConflictSession    *gitworktree.Session
	ConflictBusy       bool
	ConflictError      string
	worktree           gitworktree.Manager
	pendingToast       string

	PROpenOnly    bool
	PRRunningOnly bool
	PRMineOnly    bool

	prExtraRuns  map[string][]github.Run
	prShaFetched map[string]bool
	fetchingPRs  bool
	prevPRMerged map[int]bool

	SelectedKey   string
	SelectedJobID int64
	jobPinned     bool
	SelectedStep  int

	RealJobs []github.Job
	Jobs     []github.Job
	Steps    []github.Step

	LogLines     []github.LogLine
	StepStarts   []int
	StepHeadings map[int]string
	LineMarks    map[int]LineMark
	logJobID     int64
	logFinal     bool
	LogStatus    string
	LogPending   string
	LogResetSeq  int

	Failures []failures.Failure
	Like     []github.Build
	History  []HistoryPoint
	Previous PreviousSummary
	Estimate EstimateSummary

	cameFromKey  string
	BranchFilter string
	RunningOnly  bool
	ShowSkipped  bool

	wantCommit    string
	commitFetched string
	LastUpdated   time.Time
	Error         string

	fetchingRuns bool
	fetchingLog  bool
	inFlight     int
	jobsInFlight map[int64]bool
	pollSeq      int

	etags     map[string]github.Response
	jobsOfRun map[int64]keptJobs
	stepLogs  map[int64]*stepLogCache

	Repositories        []github.Repository
	RepositoriesLoading bool
	RepositoriesError   string
	reposFetchedAt      time.Time
	remembered          string
}

// NewController constructs a Controller and normalizes initial repository/sha options.
func NewController(client APIClient, opts Options) *Controller {
	view := opts.View
	if view == "" {
		if opts.SHA != "" && opts.PR == 0 {
			view = ViewRuns
		} else {
			view = ViewPRs
		}
	}
	wt := opts.Worktree
	if wt == nil {
		if opts.Demo {
			wt = gitworktree.NewDemoManager()
		} else {
			wt = gitworktree.NewGitManager()
		}
	}
	c := &Controller{
		client:       client,
		opts:         opts,
		worktree:     wt,
		View:         view,
		PRStage:      github.StageChecks,
		wantPR:       opts.PR,
		SelectedStep: -1,
		StepHeadings: make(map[int]string),
		LineMarks:    make(map[int]LineMark),
		jobsInFlight: make(map[int64]bool),
		etags:        make(map[string]github.Response),
		jobsOfRun:    make(map[int64]keptJobs),
		stepLogs:     make(map[int64]*stepLogCache),
		prExtraRuns:  make(map[string][]github.Run),
		prShaFetched: make(map[string]bool),
		prFiles:      make(map[int]cachedPRFiles),
		prDetails:    make(map[int]cachedPRDetail),
		prComments:   make(map[int][]github.PRComment),
		prevPRMerged: make(map[int]bool),
	}
	if opts.Repo != "" {
		if validRepoRe.MatchString(opts.Repo) {
			c.Repo = opts.Repo
		} else {
			c.Error = fmt.Sprintf("%q isn't a repository; pass it as owner/name.", opts.Repo)
		}
	}
	if opts.SHA != "" && validShaRe.MatchString(strings.ToLower(opts.SHA)) {
		c.wantCommit = strings.ToLower(opts.SHA)
	}
	return c
}

// Init kicks off initial data fetching when a repository is configured.
func (c *Controller) Init() tea.Cmd {
	if c.Repo == "" {
		return nil
	}
	return c.Refresh()
}

// Busy reports whether any API request is currently in flight.
func (c *Controller) Busy() bool {
	return c.inFlight > 0
}

// ActiveCount returns the number of active builds across all fetched builds.
func (c *Controller) ActiveCount() int {
	count := 0
	for _, b := range c.AllBuilds {
		if github.IsActive(b.State) {
			count++
		}
	}
	return count
}

// BaseBranch returns the repository's default branch, falling back to main/master.
func (c *Controller) BaseBranch() string {
	if c.DefaultBranch != "" {
		return c.DefaultBranch
	}
	for _, name := range []string{"main", "master"} {
		for _, b := range c.AllBuilds {
			if b.Branch == name {
				return name
			}
		}
	}
	if b, ok := c.SelectedBuild(); ok {
		return b.Branch
	}
	return ""
}

// MainOnly reports whether builds are filtered to the default branch.
func (c *Controller) MainOnly() bool {
	base := c.BaseBranch()
	return c.BranchFilter != "" && base != "" && c.BranchFilter == base
}

// SelectedIndex returns the index of SelectedKey in Builds, or -1 if absent.
func (c *Controller) SelectedIndex() int {
	for i, b := range c.Builds {
		if b.Key == c.SelectedKey {
			return i
		}
	}
	return -1
}

// SelectedBuild returns the currently selected build (for the active view and PR stage).
func (c *Controller) SelectedBuild() (github.Build, bool) {
	if c.View == ViewPRs {
		p, ok := c.SelectedPRPipeline()
		if !ok {
			return github.Build{}, false
		}
		if c.PRStage == github.StagePostMerge {
			return p.PostMerge, p.HasPostMerge
		}
		return p.Checks, p.HasChecks
	}
	idx := c.SelectedIndex()
	if idx < 0 {
		return github.Build{}, false
	}
	return c.Builds[idx], true
}

func (c *Controller) buildByKey(key string) (github.Build, bool) {
	for _, b := range c.AllBuilds {
		if b.Key == key {
			return b, true
		}
	}
	return github.Build{}, false
}

// SelectedJob returns the currently selected job.
func (c *Controller) SelectedJob() (github.Job, bool) {
	for _, j := range c.Jobs {
		if j.ID == c.SelectedJobID {
			return j, true
		}
	}
	return github.Job{}, false
}

// CameFromTitle returns the title of the build from which [B] was pressed.
func (c *Controller) CameFromTitle() string {
	if c.cameFromKey == "" {
		return ""
	}
	b, ok := c.buildByKey(c.cameFromKey)
	if !ok {
		return ""
	}
	return b.Title
}

// --- Async Messages ---

type defaultBranchMsg struct {
	repo   string
	branch string
}

type runsMsg struct {
	repo string
	path string
	resp github.Response
	runs []github.Run
	err  error
}

type commitRunsMsg struct {
	repo   string
	commit string
	path   string
	resp   github.Response
	runs   []github.Run
	err    error
}

type jobsMsg struct {
	repo      string
	runID     int64
	final     bool
	updatedAt string
	path      string
	resp      github.Response
	jobs      []github.Job
	err       error
}

type fullLogMsg struct {
	repo  string
	jobID int64
	raw   []byte
	err   error
}

type stepLogMsg struct {
	repo   string
	jobID  int64
	number int
	raw    []byte
	err    error
}

type reposPageMsg struct {
	page      int
	found     []github.Repository
	showPages bool
	repos     []github.Repository
	err       error
}

type prsMsg struct {
	repo      string
	path      string
	resp      github.Response
	prs       []github.PullRequest
	policy    github.RepoMergePolicy
	hasPolicy bool
	err       error
}

type prFilesMsg struct {
	repo    string
	prNum   int
	headSHA string
	files   []github.PRFile
	err     error
}

type prDetailMsg struct {
	repo      string
	prNum     int
	updatedAt string
	headSHA   string
	detail    github.PRDetail
	err       error
}

type prCommentsMsg struct {
	repo     string
	prNum    int
	comments []github.PRComment
}

type prThreadToggledMsg struct {
	repo     string
	prNum    int
	threadID string
	resolved bool
	toast    string
	err      error
}

type prFileViewedMsg struct {
	repo   string
	prNum  int
	path   string
	viewed bool
	toast  string
	err    error
}

type prMutationMsg struct {
	repo            string
	prNum           int
	toast           string
	merged          bool
	clearDrafts     bool
	refreshComments bool
	refreshDetail   bool
	err             error
}

type prShaRunsMsg struct {
	repo string
	sha  string
	path string
	resp github.Response
	runs []github.Run
	err  error
}

type currentUserMsg struct {
	login string
}

type repoMetadataMsg struct {
	repo string
	meta github.RepoMetadata
	err  error
}

// PollTickMsg triggers a scheduled background poll when its seq matches Controller.pollSeq.
type PollTickMsg struct {
	Seq int
}

// HandleMsg processes async controller messages and returns any follow-up commands.
func (c *Controller) HandleMsg(msg tea.Msg) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case defaultBranchMsg:
		c.inFlight = max(0, c.inFlight-1)
		if m.repo == c.Repo && m.branch != "" {
			c.DefaultBranch = m.branch
			if c.View == ViewRuns {
				c.rebuildJobs()
				return c.fetchJobs(), true
			}
		}
		return nil, true

	case runsMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.fetchingRuns = false
		if m.repo != c.Repo {
			return c.Refresh(), true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			return c.schedulePoll(), true
		}
		c.recordETag(m.path, m.resp)
		c.Error = ""
		if !c.opts.Demo && c.Repo != "" && c.Repo != c.remembered {
			c.remembered = c.Repo
			if c.opts.Remember != nil {
				c.opts.Remember(c.Repo)
			}
		}
		c.applyRuns(m.runs)
		return tea.Batch(c.fetchCommit(), c.fetchPRMissingRuns(), c.fetchSelectedPRFiles(), c.fetchJobs(), c.schedulePoll()), true

	case prsMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.fetchingPRs = false
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			return nil, true
		}
		c.recordETag(m.path, m.resp)
		if m.hasPolicy {
			c.MergePolicy = m.policy
		}
		c.applyPullRequests(m.prs)
		return tea.Batch(c.fetchPRMissingRuns(), c.fetchSelectedPRFiles(), c.fetchJobs()), true

	case prFilesMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.PRFilesLoading = false
		c.prFilesLoadingKey = ""
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.PRFilesError = m.err.Error()
			return nil, true
		}
		c.PRFilesError = ""
		c.prFiles[m.prNum] = cachedPRFiles{headSHA: m.headSHA, files: m.files}
		return nil, true

	case prDetailMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.PRDetailLoading = false
		c.prDetailLoadingKey = ""
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.PRDetailError = m.err.Error()
			return nil, true
		}
		c.PRDetailError = ""
		c.prDetails[m.prNum] = cachedPRDetail{
			updatedAt: m.updatedAt,
			headSHA:   m.headSHA,
			detail:    m.detail,
		}
		if len(m.detail.Threads) > 0 {
			c.prComments[m.prNum] = github.MergeCommentThreads(c.prComments[m.prNum], m.detail.Threads)
		}
		return nil, true

	case prCommentsMsg:
		c.inFlight = max(0, c.inFlight-1)
		if m.repo == c.Repo {
			c.prComments[m.prNum] = m.comments
		}
		return nil, true

	case prThreadToggledMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.PRMutating = false
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			c.pendingToast = "action failed: " + m.err.Error()
			return nil, true
		}
		c.Error = ""
		c.pendingToast = m.toast
		if list, ok := c.prComments[m.prNum]; ok {
			for i := range list {
				if list[i].ThreadID == m.threadID {
					list[i].Resolved = m.resolved
				}
			}
			c.prComments[m.prNum] = list
		}
		delete(c.prDetails, m.prNum)
		return tea.Batch(c.fetchPRComments(m.prNum), c.FetchPRDetail(m.prNum)), true

	case prFileViewedMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.PRMutating = false
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			c.pendingToast = "action failed: " + m.err.Error()
			return nil, true
		}
		c.Error = ""
		c.pendingToast = m.toast
		if cached, ok := c.prDetails[m.prNum]; ok {
			if cached.detail.ViewedFiles == nil {
				cached.detail.ViewedFiles = make(map[string]string)
			}
			if m.viewed {
				cached.detail.ViewedFiles[m.path] = "VIEWED"
			} else {
				cached.detail.ViewedFiles[m.path] = "UNVIEWED"
			}
			c.prDetails[m.prNum] = cached
		}
		return nil, true

	case prMutationMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.PRMutating = false
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			c.pendingToast = "action failed: " + m.err.Error()
			return nil, true
		}
		c.Error = ""
		c.pendingToast = m.toast
		if m.merged && m.prNum == c.SelectedPR {
			c.PRStage = github.StagePostMerge
			c.prStagePinned = false
		}
		cmds := []tea.Cmd{c.Refresh()}
		if m.refreshComments {
			cmds = append(cmds, c.fetchPRComments(m.prNum))
		}
		if m.refreshDetail {
			delete(c.prDetails, m.prNum)
			cmds = append(cmds, c.FetchPRDetail(m.prNum))
		}
		return tea.Batch(cmds...), true

	case repoMetadataMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.RepoMetaLoading = false
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.RepoMetaError = m.err.Error()
			return nil, true
		}
		c.RepoMeta = m.meta
		c.RepoMetaError = ""
		c.repoMetaOf = m.repo
		return nil, true

	case conflictPreparedMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.ConflictBusy = false
		if m.repo != c.Repo {
			if m.sess != nil {
				_ = c.worktree.AbortAndCleanup(context.Background(), m.sess)
			}
			return nil, true
		}
		if m.err != nil {
			c.ConflictError = m.err.Error()
			c.pendingToast = "conflict setup failed: " + m.err.Error()
			return nil, true
		}
		c.CleanupConflictSession()
		c.ConflictSession = m.sess
		c.ConflictError = ""
		return nil, true

	case conflictUpdatedMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.ConflictBusy = false
		if m.err != nil {
			c.ConflictError = m.err.Error()
			c.pendingToast = "conflict update failed: " + m.err.Error()
			return nil, true
		}
		c.ConflictError = ""
		if m.toast != "" {
			c.pendingToast = m.toast
		}
		return nil, true

	case conflictPushedMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.ConflictBusy = false
		if m.err != nil {
			c.ConflictError = m.err.Error()
			c.pendingToast = "conflict push failed: " + m.err.Error()
			return nil, true
		}
		c.ConflictSession = nil
		c.ConflictError = ""
		c.pendingToast = m.toast
		c.markPRMergeableLocally(m.prNum)
		return c.Refresh(), true

	case conflictAbortedMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.ConflictBusy = false
		c.ConflictSession = nil
		c.ConflictError = ""
		if m.toast != "" {
			c.pendingToast = m.toast
		}
		return nil, true

	case rerunMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.Rerunning = false
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			c.pendingToast = "rerun failed: " + m.err.Error()
			return nil, true
		}
		c.Error = ""
		c.pendingToast = m.toast
		for _, id := range m.runIDs {
			if kept, ok := c.jobsOfRun[id]; ok {
				for _, j := range kept.jobs {
					delete(c.stepLogs, j.ID)
				}
			}
			delete(c.jobsOfRun, id)
		}
		if m.fullSHA != "" {
			delete(c.prShaFetched, m.fullSHA)
			delete(c.prExtraRuns, m.fullSHA)
		}
		delete(c.etags, fmt.Sprintf("repos/%s/actions/runs?per_page=100", c.Repo))
		if m.fullSHA != "" {
			delete(c.etags, fmt.Sprintf("repos/%s/actions/runs?per_page=100&head_sha=%s", c.Repo, m.fullSHA))
		}
		c.clearJob()
		return tea.Batch(c.Refresh(), c.fetchPRMissingRuns()), true

	case prShaRunsMsg:
		c.inFlight = max(0, c.inFlight-1)
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err == nil {
			c.recordETag(m.path, m.resp)
			c.prExtraRuns[m.sha] = m.runs
			c.rebuild()
			return c.fetchJobs(), true
		}
		return nil, true

	case currentUserMsg:
		c.inFlight = max(0, c.inFlight-1)
		if m.login != "" {
			c.CurrentUser = m.login
			c.filterPRs()
			return tea.Batch(c.fetchSelectedPRFiles(), c.fetchJobs()), true
		}
		return nil, true

	case commitRunsMsg:
		c.inFlight = max(0, c.inFlight-1)
		if m.repo != c.Repo || m.commit != c.wantCommit {
			return nil, true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			return nil, true
		}
		c.recordETag(m.path, m.resp)
		c.extraRuns = m.runs
		if len(m.runs) == 0 {
			short := m.commit
			if len(short) > 7 {
				short = short[:7]
			}
			c.Error = fmt.Sprintf("GitHub has no runs for commit %s.", short)
		}
		c.rebuild()
		return c.fetchJobs(), true

	case jobsMsg:
		c.inFlight = max(0, c.inFlight-1)
		delete(c.jobsInFlight, m.runID)
		if m.repo != c.Repo {
			return nil, true
		}
		if m.err != nil {
			c.Error = m.err.Error()
			return nil, true
		}
		if m.final {
			delete(c.etags, m.path)
		} else {
			c.recordETag(m.path, m.resp)
		}
		c.jobsOfRun[m.runID] = keptJobs{
			jobs:      m.jobs,
			final:     m.final,
			updatedAt: m.updatedAt,
		}
		c.rebuildJobs()
		return c.fetchLog(), true

	case fullLogMsg:
		c.inFlight = max(0, c.inFlight-1)
		c.fetchingLog = false
		if m.repo != c.Repo {
			return nil, true
		}
		if m.jobID != c.SelectedJobID {
			return c.fetchLog(), true
		}
		if m.err != nil {
			c.setLogStatus(m.err.Error(), "")
			return nil, true
		}
		c.applyLines(m.jobID, github.ParseLog(m.raw), true)
		return nil, true

	case stepLogMsg:
		c.inFlight = max(0, c.inFlight-1)
		if m.repo != c.Repo {
			return nil, true
		}
		cache, ok := c.stepLogs[m.jobID]
		if !ok {
			cache = newStepLogCache()
			c.stepLogs[m.jobID] = cache
		}
		delete(cache.inFlight, m.number)
		if m.err == nil {
			cache.lines[m.number] = github.ParseLog(m.raw)
		} else {
			cache.misses[m.number]++
			cache.retryAt[m.number] = time.Now().Add(ActivePollInterval - time.Second)
		}
		c.showStepLogs(m.jobID)
		return nil, true

	case reposPageMsg:
		c.inFlight = max(0, c.inFlight-1)
		if m.err != nil {
			c.RepositoriesLoading = false
			c.RepositoriesError = m.err.Error()
			if len(m.found) > 0 {
				c.setRepositories(m.found)
			}
			return nil, true
		}
		all := append(slices.Clone(m.found), m.repos...)
		more := len(m.repos) == 100 && m.page < 20
		if !more {
			c.RepositoriesLoading = false
		}
		if !more || m.showPages {
			c.setRepositories(all)
		}
		if more {
			return c.fetchRepositoryPage(m.page+1, all, m.showPages), true
		}
		return nil, true

	case PollTickMsg:
		if m.Seq != c.pollSeq {
			return nil, true
		}
		return c.Refresh(), true
	}
	return nil, false
}

func (c *Controller) recordETag(path string, resp github.Response) {
	if path != "" && !resp.NotModified && resp.ETag != "" {
		c.etags[path] = resp
	}
}

func (c *Controller) cachedFor(path string) (etag string, cached []byte) {
	if prev, ok := c.etags[path]; ok {
		return prev.ETag, prev.Body
	}
	return "", nil
}

func (c *Controller) schedulePoll() tea.Cmd {
	if c.opts.DisablePoll {
		return nil
	}
	c.pollSeq++
	seq := c.pollSeq
	interval := IdlePollInterval
	if c.ActiveCount() > 0 || c.HasWaitingPostMerge() {
		interval = ActivePollInterval
	}
	return tea.Tick(interval, func(time.Time) tea.Msg {
		return PollTickMsg{Seq: seq}
	})
}

func (c *Controller) fetchDefaultBranch() tea.Cmd {
	if c.defaultBranchOf == c.Repo || c.Repo == "" {
		return nil
	}
	c.defaultBranchOf = c.Repo
	repo := c.Repo
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, fmt.Sprintf("repos/%s", repo), "")
		if err != nil {
			return defaultBranchMsg{repo: repo}
		}
		return defaultBranchMsg{
			repo:   repo,
			branch: github.ParseDefaultBranch(resp.Body),
		}
	}
}

// Refresh starts a poll for workflow runs and the repository default branch.
func (c *Controller) Refresh() tea.Cmd {
	if c.fetchingRuns || c.Repo == "" {
		return nil
	}
	c.fetchingRuns = true
	c.pollSeq++

	var cmds []tea.Cmd
	if cmd := c.fetchDefaultBranch(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	if cmd := c.fetchPullRequests(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	if c.View == ViewPRs && !c.userFetched {
		if cmd := c.fetchCurrentUser(); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	repo := c.Repo
	path := fmt.Sprintf("repos/%s/actions/runs?per_page=100", repo)
	etag, cachedBody := c.cachedFor(path)
	c.inFlight++
	cmds = append(cmds, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, path, etag)
		if err != nil {
			return runsMsg{repo: repo, path: path, err: err}
		}
		body := resp.Body
		if resp.NotModified {
			body = cachedBody
		}
		runs, parseErr := github.ParseRuns(body)
		if parseErr != nil {
			return runsMsg{repo: repo, path: path, err: parseErr}
		}
		return runsMsg{repo: repo, path: path, resp: resp, runs: runs}
	})
	return tea.Batch(cmds...)
}

func (c *Controller) fetchCommit() tea.Cmd {
	if c.wantCommit == "" {
		return nil
	}
	if len(c.wantCommit) != 40 {
		c.Error = fmt.Sprintf("Commit %s isn't among the latest builds. Pass the whole sha to find an older one.", c.wantCommit)
		c.wantCommit = ""
		return nil
	}
	if c.commitFetched == c.wantCommit {
		return nil
	}
	c.commitFetched = c.wantCommit
	repo := c.Repo
	commit := c.wantCommit
	path := fmt.Sprintf("repos/%s/actions/runs?per_page=100&head_sha=%s", repo, commit)
	etag, cachedBody := c.cachedFor(path)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, path, etag)
		if err != nil {
			return commitRunsMsg{repo: repo, commit: commit, path: path, err: err}
		}
		body := resp.Body
		if resp.NotModified {
			body = cachedBody
		}
		runs, parseErr := github.ParseRuns(body)
		if parseErr != nil {
			return commitRunsMsg{repo: repo, commit: commit, path: path, err: parseErr}
		}
		return commitRunsMsg{repo: repo, commit: commit, path: path, resp: resp, runs: runs}
	}
}

func (c *Controller) fetchRunJobs(runID int64, final bool, updatedAt string) tea.Cmd {
	if c.jobsInFlight[runID] {
		return nil
	}
	c.jobsInFlight[runID] = true
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/actions/runs/%d/jobs?per_page=100", repo, runID)
	etag, cachedBody := c.cachedFor(path)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, path, etag)
		if err != nil {
			return jobsMsg{repo: repo, runID: runID, path: path, err: err}
		}
		body := resp.Body
		if resp.NotModified {
			body = cachedBody
		}
		jobs, parseErr := github.ParseJobs(body)
		if parseErr != nil {
			return jobsMsg{repo: repo, runID: runID, path: path, err: parseErr}
		}
		return jobsMsg{
			repo:      repo,
			runID:     runID,
			final:     final,
			updatedAt: updatedAt,
			path:      path,
			resp:      resp,
			jobs:      jobs,
		}
	}
}

func (c *Controller) fetchJobs() tea.Cmd {
	if c.View != ViewRuns {
		return nil
	}
	build, ok := c.SelectedBuild()
	if !ok {
		return nil
	}
	var cmds []tea.Cmd
	for _, run := range build.Runs {
		if run.State == "skipped" && build.State != "skipped" {
			continue
		}
		kept, exists := c.jobsOfRun[run.ID]
		if exists && kept.final && kept.updatedAt == run.UpdatedAt {
			continue
		}
		if cmd := c.fetchRunJobs(run.ID, !github.IsActive(run.State), run.UpdatedAt); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if prev, hasPrev := compare.Previous(c.AllBuilds, build, c.BaseBranch()); hasPrev {
		for _, run := range prev.Runs {
			if run.State != "skipped" && !c.jobsOfRun[run.ID].final {
				if cmd := c.fetchRunJobs(run.ID, true, run.UpdatedAt); cmd != nil {
					cmds = append(cmds, cmd)
				}
			}
		}
	}
	if github.IsActive(build.State) {
		taken := 0
		for _, earlier := range c.Like {
			if earlier.State != "success" {
				continue
			}
			taken++
			if taken > EarlierBuildsLimit {
				break
			}
			for _, run := range earlier.Runs {
				if run.State != "skipped" && !c.jobsOfRun[run.ID].final {
					if cmd := c.fetchRunJobs(run.ID, true, run.UpdatedAt); cmd != nil {
						cmds = append(cmds, cmd)
					}
				}
			}
		}
	}
	if cmd := c.fetchLog(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

func (c *Controller) fetchLog() tea.Cmd {
	job, ok := c.SelectedJob()
	if !ok {
		if len(c.Jobs) == 0 {
			c.setLogStatus("", "")
		} else {
			c.setLogStatus("Pick a job to see its log.", "")
		}
		return nil
	}
	if c.fetchingLog {
		return nil
	}
	if job.State == "skipped" || (job.State == "queued" && len(job.Steps) == 0) {
		c.clearLogContent()
		if job.State == "skipped" {
			c.setLogStatus("This job was skipped, so it has no log.", "")
		} else {
			c.setLogStatus("This job is waiting for a runner.", "")
		}
		return nil
	}
	if c.logJobID == c.SelectedJobID && c.logFinal {
		return nil
	}
	if github.IsActive(job.State) {
		return c.fetchStepLogs(job)
	}

	jobID := c.SelectedJobID
	repo := c.Repo
	if c.logJobID == jobID {
		c.setLogStatus("", "")
	} else {
		c.setLogStatus("Loading log…", "")
	}
	c.fetchingLog = true
	c.inFlight++
	path := fmt.Sprintf("repos/%s/actions/jobs/%d/logs", repo, jobID)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, path, "")
		return fullLogMsg{repo: repo, jobID: jobID, raw: resp.Body, err: err}
	}
}

func (c *Controller) fetchStepLogs(job github.Job) tea.Cmd {
	jobID := job.ID
	now := time.Now()
	cache, ok := c.stepLogs[jobID]
	if !ok {
		cache = newStepLogCache()
		c.stepLogs[jobID] = cache
	}

	var cmds []tea.Cmd
	repo := c.Repo
	for _, step := range job.Steps {
		_, hasLines := cache.lines[step.Number]
		if step.Number <= 0 || github.IsActive(step.State) || step.State == "skipped" ||
			hasLines || cache.inFlight[step.Number] || cache.misses[step.Number] >= MaxStepMisses {
			continue
		}
		if retryAt, hasRetry := cache.retryAt[step.Number]; hasRetry && retryAt.After(now) {
			continue
		}
		cache.inFlight[step.Number] = true
		stepNum := step.Number
		path := fmt.Sprintf("repos/%s/actions/jobs/%d/steps/%d/logs", repo, jobID, stepNum)
		c.inFlight++
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			resp, err := c.client.Get(ctx, path, "")
			return stepLogMsg{repo: repo, jobID: jobID, number: stepNum, raw: resp.Body, err: err}
		})
	}
	c.showStepLogs(jobID)
	return tea.Batch(cmds...)
}

// FetchRepositories loads user repositories for the [G] switcher (cached for 5 minutes).
func (c *Controller) FetchRepositories() tea.Cmd {
	if c.RepositoriesLoading {
		return nil
	}
	now := time.Now()
	if !c.reposFetchedAt.IsZero() && now.Sub(c.reposFetchedAt) < 5*time.Minute && c.RepositoriesError == "" {
		return nil
	}
	c.reposFetchedAt = now
	c.RepositoriesLoading = true
	c.RepositoriesError = ""
	return c.fetchRepositoryPage(1, nil, len(c.Repositories) == 0)
}

func (c *Controller) fetchRepositoryPage(page int, found []github.Repository, showPages bool) tea.Cmd {
	path := fmt.Sprintf("user/repos?per_page=100&sort=pushed&affiliation=owner,collaborator,organization_member&page=%d", page)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, path, "")
		if err != nil {
			return reposPageMsg{page: page, found: found, showPages: showPages, err: err}
		}
		repos, parseErr := github.ParseRepositories(resp.Body)
		if parseErr != nil {
			return reposPageMsg{page: page, found: found, showPages: showPages, err: parseErr}
		}
		return reposPageMsg{page: page, found: found, showPages: showPages, repos: repos}
	}
}
