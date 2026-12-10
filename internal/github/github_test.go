package github

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func atSec(sec int) string {
	return time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format(time.RFC3339)
}

func makeTestRun(id int64, state, sha string, start, seconds int, workflow, branch, event string) Run {
	return Run{
		ID:        id,
		State:     state,
		Workflow:  workflow,
		Title:     "Change " + sha,
		Branch:    branch,
		Event:     event,
		Actor:     "mira",
		SHA:       sha[:min(7, len(sha))],
		FullSHA:   sha,
		URL:       fmt.Sprintf("https://github.com/owner/repo/actions/runs/%d", id),
		StartedAt: atSec(start),
		UpdatedAt: atSec(start + seconds),
	}
}

func TestStateMapping(t *testing.T) {
	cases := []struct {
		status     string
		conclusion string
		want       string
	}{
		{"in_progress", "", "running"},
		{"queued", "", "queued"},
		{"waiting", "", "queued"},
		{"completed", "success", "success"},
		{"completed", "timed_out", "failure"},
		{"completed", "startup_failure", "failure"},
		{"completed", "cancelled", "cancelled"},
		{"completed", "skipped", "skipped"},
		{"completed", "action_required", "queued"},
		{"completed", "neutral", "neutral"},
	}
	for _, tc := range cases {
		t.Run(tc.status+"_"+tc.conclusion, func(t *testing.T) {
			if got := State(tc.status, tc.conclusion); got != tc.want {
				t.Fatalf("State(%q, %q) = %q, want %q", tc.status, tc.conclusion, got, tc.want)
			}
		})
	}
}

func TestRepoFromRemote(t *testing.T) {
	cases := []struct {
		url  string
		want string
	}{
		{"git@github.com:wbso-ai/application.git", "wbso-ai/application"},
		{"https://github.com/basecamp/omarchy", "basecamp/omarchy"},
		{"https://github.com/basecamp/omarchy.git/", "basecamp/omarchy"},
		{"ssh://git@github.com/jankeesvw/dot.files.git", "jankeesvw/dot.files"},
		{"ssh://git@github.com:22/owner/repo", "owner/repo"},
		{"https://token@github.com/owner/repo.git\n", "owner/repo"},
		{"git@gitlab.com:owner/repo.git", ""},
		{"https://github.com.evil.example/owner/repo", ""},
		{"/srv/git/repo.git", ""},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := RepoFromRemote(tc.url); got != tc.want {
				t.Fatalf("RepoFromRemote(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}
}

func TestParseRunsAndRepositories(t *testing.T) {
	runsJSON := `{"workflow_runs":[{"id":37935804748,"name":"Tests & Deploy","display_title":"Post announcements","head_branch":"main","event":"push","actor":{"login":"mira"},"run_number":4335,"run_attempt":1,"head_sha":"7847dc23aa6e551090aff0df","html_url":"https://github.com/x","status":"in_progress","conclusion":null,"run_started_at":"2026-10-09T13:17:36Z","created_at":"2026-10-09T13:17:30Z","updated_at":"2026-10-09T13:17:49Z"}]}`
	runs, err := ParseRuns([]byte(runsJSON))
	if err != nil {
		t.Fatalf("ParseRuns failed: %v", err)
	}
	if len(runs) != 1 || runs[0].ID != 37935804748 || runs[0].State != "running" || runs[0].SHA != "7847dc2" {
		t.Fatalf("unexpected parsed run: %+v", runs)
	}

	if _, err := ParseRuns([]byte("<html>")); err == nil {
		t.Fatal("expected error on broken JSON")
	}

	reposJSON := `[{"full_name":"acme/shop","description":null,"private":true,"archived":false,"pushed_at":"2026-11-25T10:00:00Z"},{"full_name":"acme/old","description":"Gone","private":false,"archived":true,"pushed_at":"2024-01-01T00:00:00Z"}]`
	repos, err := ParseRepositories([]byte(reposJSON))
	if err != nil {
		t.Fatalf("ParseRepositories failed: %v", err)
	}
	if len(repos) != 2 || repos[0].Name != "acme/shop" || !repos[1].Archived {
		t.Fatalf("unexpected repos: %+v", repos)
	}
	if _, err := ParseRepositories([]byte(`{"message":"Bad credentials"}`)); err == nil {
		t.Fatal("expected error when repositories response is object")
	}
}

func TestParseLogAndMapStepsFixture(t *testing.T) {
	rawLog := "\xEF\xBB\xBF" +
		"2026-10-09T13:17:39.8972190Z Current runner\r\n" +
		"2026-10-09T13:17:39.9008832Z ##[group]Runner Image\n" +
		"2026-10-09T13:17:39.9028323Z ##[endgroup]\n" +
		"2026-10-09T13:17:40.0000000Z \x1b[36;1mnpm test\x1b[0m\n" +
		"2026-10-09T13:17:41.0000000Z [command]/usr/bin/git log\n" +
		"2026-10-09T13:17:42.0000000Z ##[warning]Deprecated\n" +
		"2026-10-09T13:17:43.0000000Z ##[error]Process completed with exit code 1.\n"

	lines := ParseLog([]byte(rawLog))
	if len(lines) != 6 {
		t.Fatalf("ParseLog len = %d, want 6", len(lines))
	}
	if lines[0].Text != "Current runner" || lines[1].Kind != KindGroup || lines[3].Kind != KindCommand || lines[4].Kind != KindWarning || lines[5].Kind != KindError {
		t.Fatalf("unexpected parsed log lines: %+v", lines)
	}
	if diff := lines[1].Ms - lines[0].Ms; diff < 3 || diff > 4 {
		t.Fatalf("expected millisecond precision diff 3-4ms, got %d", diff)
	}

	jobsRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "jobs.json"))
	if err != nil {
		t.Fatalf("read jobs fixture: %v", err)
	}
	logRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "test-job.log"))
	if err != nil {
		t.Fatalf("read log fixture: %v", err)
	}
	jobs, err := ParseJobs(jobsRaw)
	if err != nil {
		t.Fatalf("ParseJobs fixture: %v", err)
	}
	var testJob Job
	for _, j := range jobs {
		if j.Name == "test" {
			testJob = j
			break
		}
	}
	if testJob.ID != 139105231175 || len(testJob.Steps) != 18 {
		t.Fatalf("unexpected test job: %+v", testJob)
	}

	parsed := ParseLog(logRaw)
	starts := MapSteps(testJob.Steps, parsed)
	if len(starts) != len(testJob.Steps) {
		t.Fatalf("starts len = %d, want %d", len(starts), len(testJob.Steps))
	}
	if starts[0] != 0 || starts[3] != -1 || starts[13] < 0 {
		t.Fatalf("unexpected step mapping: %v", starts)
	}
	// Three steps in the same second: Set Rails Master Key (4), Set up Ruby (5), Install gems (6)
	if starts[4] >= starts[5] || starts[5] >= starts[6] {
		t.Fatalf("expected strictly increasing starts for same-second steps: %v", starts[4:7])
	}
}

func TestRollupBuildsAndFinishedTransitions(t *testing.T) {
	builds := RollupBuilds([]Run{
		makeTestRun(4, "running", "bbbbbbb2", 100, 50, "Tests & Deploy", "main", "push"),
		makeTestRun(3, "success", "bbbbbbb2", 101, 40, "Linting & Security", "main", "push"),
		makeTestRun(2, "success", "aaaaaaa1", 0, 400, "Tests & Deploy", "main", "push"),
		makeTestRun(1, "success", "aaaaaaa1", 2, 45, "Linting & Security", "main", "push"),
		makeTestRun(5, "success", "aaaaaaa1", 40000, 600, "Nightly", "main", "schedule"),
	})
	if len(builds) != 3 {
		t.Fatalf("builds len = %d, want 3", len(builds))
	}
	if builds[0].State != "running" || len(builds[0].RunIDs) != 2 || len(builds[0].Workflows) != 2 {
		t.Fatalf("unexpected active build: %+v", builds[0])
	}
	if builds[1].State != "success" || builds[1].Seconds != 400 || !builds[1].IsBuild {
		t.Fatalf("unexpected completed build: %+v", builds[1])
	}
	if builds[2].IsBuild {
		t.Fatalf("schedule run should not roll into commit build: %+v", builds[2])
	}

	before := RollupBuilds([]Run{
		makeTestRun(1, "running", "a", 0, 10, "CI", "main", "push"),
		makeTestRun(2, "queued", "b", 0, 10, "CI", "main", "push"),
	})
	after := RollupBuilds([]Run{
		makeTestRun(1, "failure", "a", 0, 10, "CI", "main", "push"),
		makeTestRun(2, "running", "b", 0, 10, "CI", "main", "push"),
	})
	fin := FinishedBuilds(before, after)
	if len(fin) != 1 || fin[0].Key != "a" {
		t.Fatalf("unexpected finished builds: %+v", fin)
	}
}

func TestHTTPClientETagAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/a/b":
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write([]byte(`{"default_branch":"main"}`))
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
		}
	}))
	defer srv.Close()

	client := NewHTTPClientWithBase(srv.URL, "tok", srv.Client())
	resp1, err := client.Get(t.Context(), "repos/a/b", "")
	if err != nil || resp1.ETag != `"v1"` || resp1.NotModified {
		t.Fatalf("first Get unexpected: resp=%+v err=%v", resp1, err)
	}
	resp2, err := client.Get(t.Context(), "repos/a/b", resp1.ETag)
	if err != nil || !resp2.NotModified {
		t.Fatalf("second Get unexpected: resp=%+v err=%v", resp2, err)
	}
	if _, err := client.Get(t.Context(), "missing", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := client.Get(t.Context(), "other", ""); err == nil {
		t.Fatal("expected error for 401")
	}
}

func TestDemoClientResponds(t *testing.T) {
	demo := NewDemoClient(time.Now())
	resp, err := demo.Get(t.Context(), "repos/acme/storefront/actions/runs?per_page=100", "")
	if err != nil {
		t.Fatalf("DemoClient runs error: %v", err)
	}
	runs, err := ParseRuns(resp.Body)
	if err != nil || len(runs) == 0 {
		t.Fatalf("DemoClient ParseRuns failed: len=%d err=%v", len(runs), err)
	}
	builds := RollupBuilds(runs)
	if len(builds) != 16 {
		t.Fatalf("demo builds len = %d, want 16 (15 commits + 1 schedule)", len(builds))
	}

	prResp, err := demo.Get(t.Context(), "repos/acme/storefront/pulls?state=all", "")
	if err != nil {
		t.Fatalf("DemoClient pulls error: %v", err)
	}
	prs, err := ParsePullRequests(prResp.Body)
	if err != nil || len(prs) != 5 {
		t.Fatalf("DemoClient ParsePullRequests len=%d err=%v", len(prs), err)
	}

	pipelines := AssemblePRPipelines(prs, runs, time.Now(), 20*time.Second)
	if len(pipelines) != 5 {
		t.Fatalf("pipelines len = %d, want 5", len(pipelines))
	}
	// PR #14 is merged and its merge_commit_sha post-merge deploy on main is running.
	if pipelines[1].PR.Number != 14 || !pipelines[1].HasChecks || !pipelines[1].HasPostMerge || pipelines[1].PostMerge.State != "running" {
		t.Fatalf("unexpected PR #14 pipeline: %+v", pipelines[1])
	}
}

func TestAssemblePRPipelinesSplitsClosedRunsAndGraceWindow(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 10, 0, time.UTC)
	mergedAt := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC).Format(time.RFC3339)

	prs := []PullRequest{
		{
			Number:         101,
			Title:          "Cleanup workflow on close",
			State:          "closed",
			Merged:         true,
			HeadSHA:        "head111",
			MergeCommitSHA: "merge222",
			MergedAt:       mergedAt,
		},
		{
			Number:         102,
			Title:          "Just merged awaiting dispatch",
			State:          "closed",
			Merged:         true,
			HeadSHA:        "head333",
			MergeCommitSHA: "merge444",
			MergedAt:       mergedAt,
		},
	}
	runs := []Run{
		{ID: 1, FullSHA: "head111", Event: "pull_request", State: "success", StartedAt: "2026-11-25T09:50:00Z", UpdatedAt: "2026-11-25T09:55:00Z"},
		{ID: 2, FullSHA: "head111", Event: "pull_request", State: "running", StartedAt: "2026-11-25T10:00:02Z", UpdatedAt: "2026-11-25T10:00:08Z"},
		{ID: 3, FullSHA: "merge222", Event: "push", State: "running", StartedAt: "2026-11-25T10:00:03Z", UpdatedAt: "2026-11-25T10:00:08Z"},
	}

	pipelines := AssemblePRPipelines(prs, runs, now, 20*time.Second)
	if !pipelines[0].HasChecks || pipelines[0].Checks.State != "success" || len(pipelines[0].Checks.Runs) != 1 {
		t.Fatalf("PR #101 checks should stay isolated from post-merge runs: %+v", pipelines[0].Checks)
	}
	if !pipelines[0].HasPostMerge || len(pipelines[0].PostMerge.Runs) != 2 || pipelines[0].PostMerge.State != "running" {
		t.Fatalf("PR #101 post-merge should combine push(merge) + pull_request(closed): %+v", pipelines[0].PostMerge)
	}
	if !pipelines[1].WaitingPostMerge || pipelines[1].HasPostMerge {
		t.Fatalf("PR #102 should be in WaitingPostMerge grace window: %+v", pipelines[1])
	}
}
