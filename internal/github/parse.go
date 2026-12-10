package github

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	remoteRe = regexp.MustCompile(`^(?:[a-z+]+://)?(?:[^@/]+@)?github\.com(?::\d+)?[:/]([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	ansiRe   = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	stampRe  = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z) ?`)
)

type lineMarker struct {
	prefix string
	kind   LineKind
}

var logMarkers = []lineMarker{
	{"##[group]", KindGroup},
	{"##[error]", KindError},
	{"##[warning]", KindWarning},
	{"##[command]", KindCommand},
	{"##[notice]", KindNotice},
	{"##[section]", KindGroup},
	// Some actions, actions/checkout among them, echo commands without the ##.
	{"[command]", KindCommand},
}

// ParseRuns decodes the GitHub Actions workflow runs JSON payload.
func ParseRuns(raw []byte) ([]Run, error) {
	var payload struct {
		WorkflowRuns []struct {
			ID           int64  `json:"id"`
			Name         string `json:"name"`
			DisplayTitle string `json:"display_title"`
			HeadBranch   string `json:"head_branch"`
			Event        string `json:"event"`
			Actor        struct {
				Login string `json:"login"`
			} `json:"actor"`
			RunNumber    int    `json:"run_number"`
			RunAttempt   int    `json:"run_attempt"`
			HeadSHA      string `json:"head_sha"`
			HTMLURL      string `json:"html_url"`
			Status       string `json:"status"`
			Conclusion   string `json:"conclusion"`
			RunStartedAt string `json:"run_started_at"`
			CreatedAt    string `json:"created_at"`
			UpdatedAt    string `json:"updated_at"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("GitHub sent a response that isn't JSON: %w", err)
	}
	runs := make([]Run, 0, len(payload.WorkflowRuns))
	for _, r := range payload.WorkflowRuns {
		started := r.RunStartedAt
		if started == "" {
			started = r.CreatedAt
		}
		sha := r.HeadSHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		runs = append(runs, Run{
			ID:         r.ID,
			Workflow:   r.Name,
			Title:      r.DisplayTitle,
			Branch:     r.HeadBranch,
			Event:      r.Event,
			Actor:      r.Actor.Login,
			Number:     r.RunNumber,
			Attempt:    r.RunAttempt,
			SHA:        sha,
			FullSHA:    r.HeadSHA,
			URL:        r.HTMLURL,
			Status:     r.Status,
			Conclusion: r.Conclusion,
			State:      State(r.Status, r.Conclusion),
			StartedAt:  started,
			UpdatedAt:  r.UpdatedAt,
		})
	}
	return runs, nil
}

// ParseJobs decodes the GitHub Actions run jobs JSON payload.
func ParseJobs(raw []byte) ([]Job, error) {
	var payload struct {
		Jobs []struct {
			ID           int64  `json:"id"`
			RunID        int64  `json:"run_id"`
			Name         string `json:"name"`
			WorkflowName string `json:"workflow_name"`
			Status       string `json:"status"`
			Conclusion   string `json:"conclusion"`
			HTMLURL      string `json:"html_url"`
			StartedAt    string `json:"started_at"`
			CompletedAt  string `json:"completed_at"`
			Steps        []struct {
				Number      int    `json:"number"`
				Name        string `json:"name"`
				Status      string `json:"status"`
				Conclusion  string `json:"conclusion"`
				StartedAt   string `json:"started_at"`
				CompletedAt string `json:"completed_at"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("GitHub sent a response that isn't JSON: %w", err)
	}
	jobs := make([]Job, 0, len(payload.Jobs))
	for _, j := range payload.Jobs {
		steps := make([]Step, 0, len(j.Steps))
		for _, s := range j.Steps {
			steps = append(steps, Step{
				Number:      s.Number,
				Name:        s.Name,
				State:       State(s.Status, s.Conclusion),
				StartedAt:   s.StartedAt,
				CompletedAt: s.CompletedAt,
				Line:        -1,
				Usual:       -1,
			})
		}
		jobs = append(jobs, Job{
			ID:          j.ID,
			RunID:       j.RunID,
			Name:        j.Name,
			RawWorkflow: j.WorkflowName,
			State:       State(j.Status, j.Conclusion),
			URL:         j.HTMLURL,
			StartedAt:   j.StartedAt,
			CompletedAt: j.CompletedAt,
			Start:       -1,
			End:         -1,
			Steps:       steps,
		})
	}
	return jobs, nil
}

// ParseRepositories decodes a page of user repositories from GitHub.
func ParseRepositories(raw []byte) ([]Repository, error) {
	var payload []struct {
		FullName    string `json:"full_name"`
		Description string `json:"description"`
		Private     bool   `json:"private"`
		Archived    bool   `json:"archived"`
		PushedAt    string `json:"pushed_at"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("GitHub sent a list of repositories that isn't JSON: %w", err)
	}
	repos := make([]Repository, 0, len(payload))
	for _, r := range payload {
		repos = append(repos, Repository{
			Name:        r.FullName,
			Description: r.Description,
			Private:     r.Private,
			Archived:    r.Archived,
			PushedAt:    r.PushedAt,
		})
	}
	return repos, nil
}

// ParseDefaultBranch decodes the default_branch field from repos/{owner}/{repo}.
func ParseDefaultBranch(raw []byte) string {
	var payload struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	return payload.DefaultBranch
}

// ParseUserLogin decodes the authenticated user's login from GET /user.
func ParseUserLogin(raw []byte) string {
	var payload struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	return payload.Login
}

// ParsePullRequests decodes a page of pull requests from repos/{owner}/{repo}/pulls.
func ParsePullRequests(raw []byte) ([]PullRequest, error) {
	var payload []struct {
		Number  int    `json:"number"`
		Title   string `json:"title"`
		State   string `json:"state"`
		Draft   bool   `json:"draft"`
		HTMLURL string `json:"html_url"`
		User    struct {
			Login string `json:"login"`
		} `json:"user"`
		Head struct {
			Ref string `json:"ref"`
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
		MergedAt       string `json:"merged_at"`
		MergeCommitSHA string `json:"merge_commit_sha"`
		UpdatedAt      string `json:"updated_at"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("GitHub sent pull requests that aren't JSON: %w", err)
	}
	prs := make([]PullRequest, 0, len(payload))
	for _, pr := range payload {
		prs = append(prs, PullRequest{
			Number:         pr.Number,
			Title:          pr.Title,
			State:          pr.State,
			Draft:          pr.Draft,
			Merged:         pr.MergedAt != "",
			Author:         pr.User.Login,
			HeadRef:        pr.Head.Ref,
			HeadSHA:        pr.Head.SHA,
			BaseRef:        pr.Base.Ref,
			MergedAt:       pr.MergedAt,
			MergeCommitSHA: pr.MergeCommitSHA,
			URL:            pr.HTMLURL,
			UpdatedAt:      pr.UpdatedAt,
		})
	}
	return prs, nil
}

// RepoFromRemote extracts "owner/name" from a GitHub git remote URL.
func RepoFromRemote(url string) string {
	m := remoteRe.FindStringSubmatch(strings.TrimSpace(url))
	if len(m) != 3 {
		return ""
	}
	return m[1] + "/" + m[2]
}

// ParseLog converts raw GitHub Actions log bytes into structured lines.
func ParseLog(raw []byte) []LogLine {
	text := string(raw)
	text = strings.TrimPrefix(text, "\uFEFF")
	text = ansiRe.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "\r", "")

	rawLines := strings.Split(text, "\n")
	lines := make([]LogLine, 0, len(rawLines))
	for _, rawLine := range rawLines {
		var line LogLine
		rest := rawLine
		if loc := stampRe.FindStringSubmatchIndex(rest); loc != nil {
			stampStr := rest[loc[2]:loc[3]]
			if when, ok := ParseTime(stampStr); ok {
				line.Time = when.Local().Format("15:04:05")
				line.Ms = when.UnixMilli()
			}
			rest = rest[loc[1]:]
		}
		if strings.HasPrefix(rest, "##[endgroup]") {
			continue
		}
		for _, m := range logMarkers {
			if strings.HasPrefix(rest, m.prefix) {
				rest = rest[len(m.prefix):]
				line.Kind = m.kind
				break
			}
		}
		line.Text = rest
		lines = append(lines, line)
	}
	if len(lines) > 0 {
		last := lines[len(lines)-1]
		if last.Text == "" && last.Time == "" {
			lines = lines[:len(lines)-1]
		}
	}
	return lines
}

// TimeLocation parses local time safely even if time package isn't otherwise referenced.
var _ = time.UTC
