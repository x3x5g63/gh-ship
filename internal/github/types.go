package github

import "time"

// LineKind classifies a parsed GitHub Actions log line.
type LineKind int

const (
	KindPlain LineKind = iota
	KindGroup
	KindError
	KindWarning
	KindCommand
	KindNotice
)

// LogLine represents a single parsed line from a job or step log.
type LogLine struct {
	Time string
	Text string
	Kind LineKind
	Ms   int64
}

// Step represents a single step inside a GitHub Actions job.
type Step struct {
	Number      int
	Name        string
	State       string
	StartedAt   string
	CompletedAt string
	Line        int     // Mapped line index in the log, or -1 if unmapped.
	Pending     bool    // Currently running and waiting for log output.
	Seconds     int     // Completed duration in seconds.
	Usual       float64 // Median historical duration in seconds, or -1 if unknown.
}

// Job represents a single GitHub Actions job (or a predicted future job when Expected is true).
type Job struct {
	ID          int64
	RunID       int64
	Key         string // "<workflow>/<name>"
	Name        string
	Workflow    string // Non-empty in timeline when a build has multiple workflows.
	RawWorkflow string // Always preserves the owning workflow name.
	State       string
	URL         string
	StartedAt   string
	CompletedAt string
	Start       float64 // Offset in seconds from build start, or -1 if unstarted.
	End         float64 // Offset in seconds from build start, or -1 if unfinished.
	Expected    bool    // Predicted from earlier builds, not yet created by GitHub.
	Steps       []Step
}

// Run represents a single GitHub Actions workflow run.
type Run struct {
	ID         int64
	Workflow   string
	Title      string
	Branch     string
	Event      string
	Actor      string
	Number     int
	Attempt    int
	SHA        string
	FullSHA    string
	URL        string
	Status     string
	Conclusion string
	State      string
	StartedAt  string
	UpdatedAt  string
}

// Build rolls up all workflow runs triggered by a single commit (or a standalone non-build run).
type Build struct {
	Key       string
	IsBuild   bool
	SHA       string
	FullSHA   string
	Title     string
	Branch    string
	Event     string
	Actor     string
	URL       string
	State     string
	Failing   bool // True when a job failed while other runs of the build are still active.
	StartedAt string
	EndedAt   string
	Seconds   int
	Usual     float64 // Median duration of like builds for list row progress.
	Workflows []string
	RunIDs    []int64
	Runs      []Run
}

// Repository represents a GitHub repository shown in the repository switcher.
type Repository struct {
	Name        string
	Description string
	Private     bool
	Archived    bool
	PushedAt    string
	Typed       bool // Synthetic entry for an arbitrary owner/name typed by the user.
}

const (
	StageChecks    = "checks"
	StagePostMerge = "post_merge"

	ReviewApprove        = "APPROVE"
	ReviewRequestChanges = "REQUEST_CHANGES"
	ReviewComment        = "COMMENT"

	MergeMethodSquash = "squash"
	MergeMethodMerge  = "merge"
	MergeMethodRebase = "rebase"
)

// RepoMergePolicy records which merge strategies a repository allows.
type RepoMergePolicy struct {
	MergeCommitAllowed bool
	SquashMergeAllowed bool
	RebaseMergeAllowed bool
}

// AllowedMethods returns the repository's permitted merge methods in display order.
func (p RepoMergePolicy) AllowedMethods() []string {
	var methods []string
	if p.SquashMergeAllowed {
		methods = append(methods, MergeMethodSquash)
	}
	if p.MergeCommitAllowed {
		methods = append(methods, MergeMethodMerge)
	}
	if p.RebaseMergeAllowed {
		methods = append(methods, MergeMethodRebase)
	}
	if len(methods) == 0 {
		return []string{MergeMethodSquash, MergeMethodMerge, MergeMethodRebase}
	}
	return methods
}

// PRFile represents a single changed file and patch returned by GitHub's PR files endpoint.
type PRFile struct {
	Filename         string
	PreviousFilename string
	Status           string // added, modified, removed, renamed
	Additions        int
	Deletions        int
	Changes          int
	Patch            string
}

// PullRequest represents a GitHub pull request with its head, merge, conflict, and review metadata.
type PullRequest struct {
	Number              int
	Title               string
	Body                string
	State               string // open, closed
	Draft               bool
	Merged              bool
	Author              string
	HeadRef             string
	HeadSHA             string
	HeadRepo            string
	BaseRef             string
	MergedAt            string
	MergeCommitSHA      string
	Mergeable           string // MERGEABLE, CONFLICTING, UNKNOWN, or ""
	MergeStateStatus    string // CLEAN, BEHIND, BLOCKED, DIRTY, DRAFT, HAS_HOOKS, UNKNOWN, UNSTABLE, or ""
	ReviewDecision      string // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED, or ""
	Additions           int
	Deletions           int
	ChangedFiles        int
	IsCrossRepo         bool
	MaintainerCanModify bool
	URL                 string
	UpdatedAt           string
}

// IsBehind reports whether the PR head branch is behind its base branch.
func (p PullRequest) IsBehind() bool {
	return p.MergeStateStatus == "BEHIND"
}

// LifecycleState returns a canonical label: "draft", "open", "merged", or "closed".
func (p PullRequest) LifecycleState() string {
	if p.Merged || p.MergedAt != "" {
		return "merged"
	}
	if p.State == "closed" {
		return "closed"
	}
	if p.Draft {
		return "draft"
	}
	return "open"
}

// PRPipeline binds a PullRequest to its pre-merge checks and post-merge pipeline builds.
type PRPipeline struct {
	PR               PullRequest
	Checks           Build
	HasChecks        bool
	PostMerge        Build
	HasPostMerge     bool
	WaitingPostMerge bool
}

// PRLabel represents a GitHub label attached to a pull request or repository.
type PRLabel struct {
	ID          string
	Name        string
	Color       string
	Description string
}

// RepoActor represents an assignable user / potential reviewer in a repository.
type RepoActor struct {
	ID    string
	Login string
	Name  string
}

// RepoMetadata holds repository labels and assignable users for metadata pickers.
type RepoMetadata struct {
	Labels          []PRLabel
	AssignableUsers []RepoActor
}

// Reaction represents an emoji reaction group on a PR, comment, or review.
type Reaction struct {
	Content       string // THUMBS_UP, THUMBS_DOWN, LAUGH, HOORAY, CONFUSED, HEART, ROCKET, EYES
	Count         int
	ViewerReacted bool
}

// ReactionOptions lists GitHub's 8 standard reaction contents in display order.
var ReactionOptions = []struct {
	Content string
	Emoji   string
	Label   string
}{
	{"THUMBS_UP", "👍", "+1"},
	{"THUMBS_DOWN", "👎", "-1"},
	{"LAUGH", "😄", "laugh"},
	{"HOORAY", "🎉", "hooray"},
	{"CONFUSED", "😕", "confused"},
	{"HEART", "❤️", "heart"},
	{"ROCKET", "🚀", "rocket"},
	{"EYES", "👀", "eyes"},
}

// ReactionEmoji returns the terminal emoji for a GitHub ReactionContent enum.
func ReactionEmoji(content string) string {
	for _, opt := range ReactionOptions {
		if opt.Content == content {
			return opt.Emoji
		}
	}
	return content
}

// PendingReview represents the authenticated user's unsubmitted GitHub review.
type PendingReview struct {
	ID   string
	Body string
}

// PRReviewer represents a reviewer on a pull request (requested or having submitted a review).
type PRReviewer struct {
	Login     string
	State     string // APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED, PENDING
	Requested bool
}

// PRLinkedIssue represents an issue linked to/closed by a pull request.
type PRLinkedIssue struct {
	Number int
	Title  string
	State  string // OPEN, CLOSED
	URL    string
}

// PRCommit represents a single commit belonging to a pull request.
type PRCommit struct {
	OID         string
	ShortSHA    string
	Message     string
	Author      string
	CommittedAt string
	CheckState  string // success, failure, running, neutral, ""
}

// PRTimelineKind identifies the event type on a PR Conversation timeline.
type PRTimelineKind string

const (
	TimelineComment          PRTimelineKind = "comment"
	TimelineReview           PRTimelineKind = "review"
	TimelineCommit           PRTimelineKind = "commit"
	TimelineLabeled          PRTimelineKind = "labeled"
	TimelineReadyForReview   PRTimelineKind = "ready_for_review"
	TimelineConvertedToDraft PRTimelineKind = "converted_to_draft"
	TimelineMerged           PRTimelineKind = "merged"
	TimelineClosed           PRTimelineKind = "closed"
	TimelineReopened         PRTimelineKind = "reopened"
	TimelineReviewRequested  PRTimelineKind = "review_requested"
)

// PRTimelineItem represents one chronological entry on a PR Conversation timeline.
type PRTimelineItem struct {
	Kind            PRTimelineKind
	ID              string
	Actor           string
	ActorRole       string // OWNER, MEMBER, COLLABORATOR, CONTRIBUTOR, NONE, etc.
	Body            string
	State           string // Review state or commit check state
	CreatedAt       string
	CommitSHA       string
	CommitMsg       string
	LabelName       string
	LabelColor      string
	TargetLogin     string
	Comments        []PRComment
	Reactions       []Reaction
	ViewerDidAuthor bool
	ViewerCanUpdate bool
	ViewerCanDelete bool
	ViewerCanReact  bool
}

// PRDetail holds full GitHub PR page metadata, timeline, commits, viewed states, and threads.
type PRDetail struct {
	Number            int
	NodeID            string
	UpdatedAt         string
	HeadSHA           string
	AuthorAssociation string
	Reviewers         []PRReviewer
	Assignees         []string
	Labels            []PRLabel
	Milestone         string
	LinkedIssues      []PRLinkedIssue
	Commits           []PRCommit
	Timeline          []PRTimelineItem
	ViewedFiles       map[string]string // path -> VIEWED, UNVIEWED, DISMISSED
	Threads           []PRComment
	BodyReactions     []Reaction
	ViewerCanReact    bool
	PendingReview     *PendingReview
}

// State maps GitHub Actions status and conclusion strings into Omaci's canonical state.
func State(status, conclusion string) string {
	if status == "in_progress" {
		return "running"
	}
	if status != "completed" {
		return "queued"
	}
	switch conclusion {
	case "success":
		return "success"
	case "failure", "timed_out", "startup_failure":
		return "failure"
	case "cancelled":
		return "cancelled"
	case "skipped":
		return "skipped"
	case "action_required":
		return "queued"
	default:
		return "neutral"
	}
}

// IsActive reports whether a state is still in progress or waiting to run.
func IsActive(state string) bool {
	return state == "running" || state == "queued"
}

// ParseTime parses an ISO-8601/RFC3339 timestamp from GitHub.
func ParseTime(iso string) (time.Time, bool) {
	if iso == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// Ms returns epoch milliseconds for an ISO timestamp, or 0 if empty/invalid.
func Ms(iso string) int64 {
	t, ok := ParseTime(iso)
	if !ok {
		return 0
	}
	return t.UnixMilli()
}

// SecondsBetween returns whole rounded non-negative seconds between two ISO timestamps.
func SecondsBetween(from, to string) int {
	a, b := Ms(from), Ms(to)
	if a == 0 || b == 0 {
		return 0
	}
	diff := (b - a + 500) / 1000
	if diff < 0 {
		return 0
	}
	return int(diff)
}
