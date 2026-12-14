package github

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

	gqlResp, err := demo.GraphQL(t.Context(), PRListGraphQLQuery, nil)
	if err != nil {
		t.Fatalf("DemoClient GraphQL error: %v", err)
	}
	gqlPRs, policy, err := ParsePRListGraphQL(gqlResp.Body)
	if err != nil || len(gqlPRs) != 5 || !policy.SquashMergeAllowed {
		t.Fatalf("ParsePRListGraphQL failed: prs=%d policy=%+v err=%v", len(gqlPRs), policy, err)
	}
	if gqlPRs[2].Number != 13 || gqlPRs[2].Mergeable != "CONFLICTING" || gqlPRs[2].ReviewDecision != "CHANGES_REQUESTED" {
		t.Fatalf("expected PR #13 conflict + changes_requested, got %+v", gqlPRs[2])
	}

	filesResp, err := demo.Get(t.Context(), "repos/acme/storefront/pulls/15/files?per_page=100", "")
	if err != nil {
		t.Fatalf("DemoClient PR files error: %v", err)
	}
	files, err := ParsePRFiles(filesResp.Body)
	if err != nil || len(files) != 2 || files[0].Patch == "" {
		t.Fatalf("ParsePRFiles failed: files=%+v err=%v", files, err)
	}

	// Verify PRDetailGraphQLQuery + mutations on DemoClient.
	detailResp, err := demo.GraphQL(t.Context(), PRDetailGraphQLQuery, map[string]any{"owner": "acme", "name": "storefront", "number": 15})
	if err != nil {
		t.Fatalf("DemoClient PRDetailGraphQLQuery error: %v", err)
	}
	detail15, err := ParsePRDetailGraphQL(detailResp.Body)
	if err != nil {
		t.Fatalf("ParsePRDetailGraphQL error: %v", err)
	}
	if detail15.Number != 15 || detail15.NodeID != "PR_demo_15" || detail15.Milestone != "v2.4 Checkout" {
		t.Fatalf("unexpected PR #15 detail header: %+v", detail15)
	}
	if len(detail15.Labels) != 2 || len(detail15.Reviewers) != 1 || detail15.Reviewers[0].Login != "tomas" || !detail15.Reviewers[0].Requested {
		t.Fatalf("unexpected PR #15 sidebar metadata: labels=%+v reviewers=%+v", detail15.Labels, detail15.Reviewers)
	}
	if len(detail15.LinkedIssues) != 1 || detail15.LinkedIssues[0].Number != 412 {
		t.Fatalf("unexpected PR #15 linked issues: %+v", detail15.LinkedIssues)
	}
	if len(detail15.Commits) != 1 || detail15.Commits[0].ShortSHA != "9a2d5ef" || detail15.Commits[0].CheckState != "running" {
		t.Fatalf("unexpected PR #15 commits: %+v", detail15.Commits)
	}
	if detail15.ViewedFiles["app/javascript/controllers/apple_pay_controller.js"] != "VIEWED" {
		t.Fatalf("unexpected viewed files map: %+v", detail15.ViewedFiles)
	}
	if len(detail15.Timeline) != 4 || detail15.Timeline[3].Kind != TimelineComment {
		t.Fatalf("unexpected PR #15 timeline: %+v", detail15.Timeline)
	}

	// Post a PR conversation comment, reply to thread on PR #13, toggle viewed & draft mutations.
	if _, err := demo.Post(t.Context(), "repos/acme/storefront/issues/15/comments", map[string]any{"body": "Ship it!"}); err != nil {
		t.Fatalf("DemoClient issue comment error: %v", err)
	}
	if _, err := demo.GraphQL(t.Context(), MarkFileAsViewedMutation, map[string]any{
		"pullRequestId": "PR_demo_15",
		"path":          "app/views/checkouts/show.html.erb",
	}); err != nil {
		t.Fatalf("MarkFileAsViewedMutation error: %v", err)
	}
	if _, err := demo.GraphQL(t.Context(), ConvertPullRequestToDraftMutation, map[string]any{"pullRequestId": "PR_demo_15"}); err != nil {
		t.Fatalf("ConvertPullRequestToDraftMutation error: %v", err)
	}
	if _, err := demo.GraphQL(t.Context(), AddPullRequestReviewThreadReplyMutation, map[string]any{
		"threadId": "PRRT_demo_5001",
		"body":     "Subtotal only, updating spec.",
	}); err != nil {
		t.Fatalf("AddPullRequestReviewThreadReplyMutation error: %v", err)
	}
	detail15After, err := demo.GraphQL(t.Context(), PRDetailGraphQLQuery, map[string]any{"owner": "acme", "name": "storefront", "number": 15})
	if err != nil {
		t.Fatalf("reload PR #15 detail error: %v", err)
	}
	parsedAfter, err := ParsePRDetailGraphQL(detail15After.Body)
	if err != nil {
		t.Fatalf("ParsePRDetailGraphQL after mutations error: %v", err)
	}
	if len(parsedAfter.Timeline) != 5 || parsedAfter.ViewedFiles["app/views/checkouts/show.html.erb"] != "VIEWED" {
		t.Fatalf("expected updated timeline (5) and viewed file, got timeline=%d viewed=%+v", len(parsedAfter.Timeline), parsedAfter.ViewedFiles)
	}
	detail13Resp, err := demo.GraphQL(t.Context(), PRDetailGraphQLQuery, map[string]any{"owner": "acme", "name": "storefront", "number": 13})
	if err != nil {
		t.Fatalf("PR #13 detail error: %v", err)
	}
	parsed13, err := ParsePRDetailGraphQL(detail13Resp.Body)
	if err != nil {
		t.Fatalf("ParsePRDetailGraphQL #13 error: %v", err)
	}
	if len(parsed13.Threads) != 2 || parsed13.Threads[1].Body != "Subtotal only, updating spec." {
		t.Fatalf("expected 2 comments on PR #13 thread after reply, got %+v", parsed13.Threads)
	}
	// Guard against GraphQL schema regressions: PullRequestReview.comments must not request diffSide/startDiffSide.
	if _, afterReview, ok := strings.Cut(PRDetailGraphQLQuery, "... on PullRequestReview"); ok {
		if strings.Contains(afterReview, "diffSide") || strings.Contains(afterReview, "startDiffSide") {
			t.Fatalf("PullRequestReview.comments must not query diffSide/startDiffSide (unsupported on PullRequestReviewComment)")
		}
	}
	// Verify string fullDatabaseId values returned by live GitHub GraphQL parse cleanly.
	liveSample := `{
	  "data": {
	    "repository": {
	      "pullRequest": {
	        "id": "PR_live_6",
	        "number": 6,
	        "updatedAt": "2026-12-11T04:23:19Z",
	        "headRefOid": "26debab3719bd48cd0d9fac2b2234c245f790823",
	        "authorAssociation": "OWNER",
	        "reviewThreads": {
	          "nodes": [{
	            "id": "PRRT_live_1",
	            "isResolved": true,
	            "path": "docs/v2-guide.md",
	            "line": 5,
	            "diffSide": "RIGHT",
	            "startLine": 3,
	            "startDiffSide": "RIGHT",
	            "comments": {"nodes": [{"fullDatabaseId": "4882818790", "body": "sample", "createdAt": "2026-12-11T03:46:45Z", "author": {"login": "x3x5g63"}}]}
	          }]
	        },
	        "timelineItems": {
	          "nodes": [{
	            "__typename": "PullRequestReview",
	            "id": "PRR_live_1",
	            "author": {"login": "x3x5g63"},
	            "authorAssociation": "OWNER",
	            "body": "",
	            "state": "COMMENTED",
	            "createdAt": "2026-12-11T03:46:45Z",
	            "comments": {"nodes": [{"fullDatabaseId": "4882818790", "path": "docs/v2-guide.md", "line": 5, "startLine": 3, "body": "sample", "createdAt": "2026-12-11T03:46:45Z", "author": {"login": "x3x5g63"}}]}
	          }]
	        }
	      }
	    }
	  }
	}`
	liveParsed, err := ParsePRDetailGraphQL([]byte(liveSample))
	if err != nil {
		t.Fatalf("ParsePRDetailGraphQL live sample error: %v", err)
	}
	if len(liveParsed.Threads) != 1 || liveParsed.Threads[0].ID != 4882818790 || len(liveParsed.Timeline) != 1 || liveParsed.Timeline[0].Comments[0].ID != 4882818790 {
		t.Fatalf("expected string fullDatabaseId 4882818790 parsed, got threads=%+v timeline=%+v", liveParsed.Threads, liveParsed.Timeline)
	}
}

func TestHTTPClientPostPutAndGraphQL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			_, _ = w.Write([]byte(`{"errors":[{"message":"Bad query"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/a/b/pulls/1/reviews":
			_, _ = w.Write([]byte(`{"id":42}`))
		case r.Method == http.MethodPut && r.URL.Path == "/repos/a/b/pulls/1/merge":
			_, _ = w.Write([]byte(`{"merged":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewHTTPClientWithBase(srv.URL, "tok", srv.Client())
	if _, err := client.GraphQL(t.Context(), "query{}", nil); err == nil {
		t.Fatal("expected GraphQL errors array to return error")
	}
	if _, err := client.Post(t.Context(), "repos/a/b/pulls/1/reviews", map[string]any{"event": ReviewApprove}); err != nil {
		t.Fatalf("Post review error: %v", err)
	}
	if _, err := client.Put(t.Context(), "repos/a/b/pulls/1/merge", map[string]any{"merge_method": MergeMethodSquash}); err != nil {
		t.Fatalf("Put merge error: %v", err)
	}
}

func TestExtractGitHubErrorDetails(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "string errors array",
			body: `{"message":"Unprocessable Entity","errors":["Review Can not approve your own pull request"]}`,
			want: "Unprocessable Entity (Review Can not approve your own pull request)",
		},
		{
			name: "object errors array",
			body: `{"message":"Validation Failed","errors":[{"resource":"PullRequestReviewComment","field":"line","code":"invalid"}]}`,
			want: "Validation Failed (line invalid)",
		},
		{
			name: "message only",
			body: `{"message":"Not Found"}`,
			want: "Not Found",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractGitHubError([]byte(tc.body)); got != tc.want {
				t.Fatalf("extractGitHubError = %q, want %q", got, tc.want)
			}
		})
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

func TestParsePatchLinesAndComments(t *testing.T) {
	patch := "@@ -10,4 +10,5 @@\n ctx1\n-old line\n+new line 1\n+new line 2\n ctx2"
	lines := ParsePatchLines(patch)
	if len(lines) != 6 {
		t.Fatalf("ParsePatchLines len = %d, want 6", len(lines))
	}
	tests := []struct {
		idx      int
		wantKind string
		wantSide string
		wantLine int
		wantOK   bool
	}{
		{0, "hunk", "", 0, false},
		{1, "context", "RIGHT", 10, true},
		{2, "del", "LEFT", 11, true},
		{3, "add", "RIGHT", 11, true},
		{4, "add", "RIGHT", 12, true},
		{5, "context", "RIGHT", 13, true},
	}
	for _, tc := range tests {
		got := lines[tc.idx]
		side, line, ok := got.CommentTarget()
		if got.Kind != tc.wantKind || side != tc.wantSide || line != tc.wantLine || ok != tc.wantOK {
			t.Fatalf("line %d = (%q, %q, %d, %v), want (%q, %q, %d, %v)",
				tc.idx, got.Kind, side, line, ok, tc.wantKind, tc.wantSide, tc.wantLine, tc.wantOK)
		}
	}

	raw := `[{"id":7,"path":"a.go","side":"RIGHT","line":12,"start_side":"RIGHT","start_line":11,"body":"check range","user":{"login":"mira"}}]`
	cms, err := ParsePRComments([]byte(raw))
	if err != nil || len(cms) != 1 || cms[0].StartLine != 11 || cms[0].Line != 12 || cms[0].Author != "mira" {
		t.Fatalf("ParsePRComments unexpected: cms=%+v err=%v", cms, err)
	}
}

func TestDemoClientInlineCommentsAndReviews(t *testing.T) {
	demo := NewDemoClient(time.Now())
	resp13, err := demo.Get(t.Context(), "repos/acme/storefront/pulls/13/comments", "")
	if err != nil {
		t.Fatalf("Get PR #13 comments error: %v", err)
	}
	cms13, err := ParsePRComments(resp13.Body)
	if err != nil || len(cms13) != 1 || cms13[0].StartLine != 14 || cms13[0].Line != 16 {
		t.Fatalf("expected seeded multi-line comment on PR #13, got %+v err=%v", cms13, err)
	}

	if _, err := demo.Post(t.Context(), "repos/acme/storefront/pulls/15/comments", map[string]any{
		"path":      "app/javascript/controllers/apple_pay_controller.js",
		"side":      "RIGHT",
		"line":      6,
		"commit_id": "abc123",
		"body":      "handle fallback",
	}); err != nil {
		t.Fatalf("Post inline comment error: %v", err)
	}
	if _, err := demo.Post(t.Context(), "repos/acme/storefront/pulls/15/reviews", map[string]any{
		"event": ReviewComment,
		"body":  "summary",
		"comments": []map[string]any{
			{"path": "app/javascript/controllers/apple_pay_controller.js", "side": "RIGHT", "start_side": "RIGHT", "start_line": 2, "line": 4, "body": "nice"},
		},
	}); err != nil {
		t.Fatalf("Post review with comments error: %v", err)
	}

	resp15, err := demo.Get(t.Context(), "repos/acme/storefront/pulls/15/comments", "")
	if err != nil {
		t.Fatalf("Get PR #15 comments error: %v", err)
	}
	cms15, err := ParsePRComments(resp15.Body)
	if err != nil || len(cms15) != 2 {
		t.Fatalf("expected 2 persisted comments on PR #15, got %+v err=%v", cms15, err)
	}
}

func TestDemoClientRerunFailedJobsAndAll(t *testing.T) {
	demo := NewDemoClient(time.Now())
	// Run 9026 is PR #13 Tests & Deploy (failure).
	if _, err := demo.Post(t.Context(), "repos/acme/storefront/actions/runs/9026/rerun-failed-jobs", map[string]any{}); err != nil {
		t.Fatalf("Post rerun-failed-jobs error: %v", err)
	}
	runsResp, err := demo.Get(t.Context(), "repos/acme/storefront/actions/runs?per_page=100", "")
	if err != nil {
		t.Fatalf("Get runs after rerun error: %v", err)
	}
	runs, err := ParseRuns(runsResp.Body)
	if err != nil {
		t.Fatalf("ParseRuns after rerun error: %v", err)
	}
	var foundRunning bool
	for _, r := range runs {
		if r.ID == 9026 {
			foundRunning = r.State == "running"
			break
		}
	}
	if !foundRunning {
		t.Fatal("expected run 9026 to transition to running after rerun-failed-jobs")
	}

	jobsResp, err := demo.Get(t.Context(), "repos/acme/storefront/actions/runs/9026/jobs?per_page=100", "")
	if err != nil {
		t.Fatalf("Get jobs after rerun error: %v", err)
	}
	jobs, err := ParseJobs(jobsResp.Body)
	if err != nil || len(jobs) == 0 {
		t.Fatalf("ParseJobs after rerun failed: len=%d err=%v", len(jobs), err)
	}
	// Under failedOnly, previously passing 'changes' stays success while 'test' becomes running.
	var changesOK, testActive bool
	for _, j := range jobs {
		switch j.Name {
		case "changes":
			changesOK = j.State == "success"
		case "test":
			testActive = j.State == "running" || j.State == "queued"
		}
	}
	if !changesOK || !testActive {
		t.Fatalf("unexpected job states under rerun-failed-jobs: %+v", jobs)
	}

	// Run 9010 is failed commit #5; test rerun all jobs.
	if _, err := demo.Post(t.Context(), "repos/acme/storefront/actions/runs/9010/rerun", map[string]any{}); err != nil {
		t.Fatalf("Post rerun error: %v", err)
	}
}

func TestParseAndResolveReviewThreads(t *testing.T) {
	demo := NewDemoClient(time.Now())

	gqlResp, err := demo.GraphQL(t.Context(), PRReviewThreadsGraphQLQuery, map[string]any{"owner": "acme", "name": "storefront", "number": 13})
	if err != nil {
		t.Fatalf("GraphQL reviewThreads error: %v", err)
	}
	threads, err := ParsePRReviewThreads(gqlResp.Body)
	if err != nil || len(threads) != 1 || threads[0].ThreadID != "PRRT_demo_5001" || threads[0].Resolved {
		t.Fatalf("unexpected parsed threads: %+v err=%v", threads, err)
	}

	restResp, err := demo.Get(t.Context(), "repos/acme/storefront/pulls/13/comments", "")
	if err != nil {
		t.Fatalf("Get comments error: %v", err)
	}
	restCms, err := ParsePRComments(restResp.Body)
	if err != nil {
		t.Fatalf("ParsePRComments error: %v", err)
	}
	merged := MergeCommentThreads(restCms, threads)
	if len(merged) != 1 || merged[0].ThreadID != "PRRT_demo_5001" {
		t.Fatalf("MergeCommentThreads unexpected: %+v", merged)
	}

	if _, err := demo.GraphQL(t.Context(), ResolveReviewThreadMutation, map[string]any{"threadId": "PRRT_demo_5001"}); err != nil {
		t.Fatalf("resolveReviewThread error: %v", err)
	}
	afterResolveResp, _ := demo.GraphQL(t.Context(), PRReviewThreadsGraphQLQuery, map[string]any{"owner": "acme", "name": "storefront", "number": 13})
	afterResolve, _ := ParsePRReviewThreads(afterResolveResp.Body)
	if len(afterResolve) != 1 || !afterResolve[0].Resolved {
		t.Fatalf("expected thread resolved=true, got %+v", afterResolve)
	}

	if _, err := demo.GraphQL(t.Context(), UnresolveReviewThreadMutation, map[string]any{"threadId": "PRRT_demo_5001"}); err != nil {
		t.Fatalf("unresolveReviewThread error: %v", err)
	}
	afterReopenResp, _ := demo.GraphQL(t.Context(), PRReviewThreadsGraphQLQuery, map[string]any{"owner": "acme", "name": "storefront", "number": 13})
	afterReopen, _ := ParsePRReviewThreads(afterReopenResp.Body)
	if len(afterReopen) != 1 || afterReopen[0].Resolved {
		t.Fatalf("expected thread resolved=false after unresolve, got %+v", afterReopen)
	}
}

func TestMergeStateStatusAndUpdateBranch(t *testing.T) {
	demo := NewDemoClient(time.Now())
	gqlResp, err := demo.GraphQL(t.Context(), PRListGraphQLQuery, nil)
	if err != nil {
		t.Fatalf("GraphQL PRList error: %v", err)
	}
	prs, _, err := ParsePRListGraphQL(gqlResp.Body)
	if err != nil {
		t.Fatalf("ParsePRListGraphQL error: %v", err)
	}
	if prs[0].Number != 15 || !prs[0].IsBehind() || prs[0].MergeStateStatus != "BEHIND" {
		t.Fatalf("expected PR #15 MergeStateStatus=BEHIND, got %+v", prs[0])
	}

	if _, err := demo.Put(t.Context(), "repos/acme/storefront/pulls/13/update-branch", map[string]any{}); err == nil {
		t.Fatal("expected update-branch on conflicting PR #13 to return error")
	}
	resp, err := demo.Put(t.Context(), "repos/acme/storefront/pulls/15/update-branch", map[string]any{"expected_head_sha": prs[0].HeadSHA})
	if err != nil || resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted from update-branch on PR #15, got status=%d err=%v", resp.StatusCode, err)
	}

	afterResp, _ := demo.GraphQL(t.Context(), PRListGraphQLQuery, nil)
	afterPRs, _, _ := ParsePRListGraphQL(afterResp.Body)
	if afterPRs[0].IsBehind() || afterPRs[0].MergeStateStatus != "CLEAN" {
		t.Fatalf("expected PR #15 MergeStateStatus=CLEAN after update-branch, got %+v", afterPRs[0])
	}
}

func TestParsePRDetailFileLevelThreadSubjectType(t *testing.T) {
	raw := []byte(`{
	  "data": {
	    "repository": {
	      "pullRequest": {
	        "number": 42,
	        "id": "PR_kwDO42",
	        "reviewThreads": {
	          "nodes": [
	            {
	              "id": "PRRT_file",
	              "isResolved": false,
	              "subjectType": "FILE",
	              "path": "main.go",
	              "line": 1,
	              "diffSide": "RIGHT",
	              "comments": {
	                "nodes": [
	                  {"fullDatabaseId": 999, "body": "File-level note", "createdAt": "2026-12-10T00:00:00Z", "author": {"login": "alice"}}
	                ]
	              }
	            }
	          ]
	        }
	      }
	    }
	  }
	}`)
	detail, err := ParsePRDetailGraphQL(raw)
	if err != nil {
		t.Fatalf("ParsePRDetailGraphQL error: %v", err)
	}
	if len(detail.Threads) != 1 || detail.Threads[0].SubjectType != "FILE" {
		t.Fatalf("expected SubjectType=FILE on parsed thread, got %+v", detail.Threads)
	}
}

func TestParsePRPulseGraphQL(t *testing.T) {
	raw := []byte(`{
	  "data": {
	    "repository": {
	      "pullRequest": {
	        "id": "PR_kwDO15",
	        "number": 15,
	        "state": "OPEN",
	        "isDraft": false,
	        "reviewDecision": "APPROVED",
	        "mergeable": "MERGEABLE",
	        "mergeStateStatus": "CLEAN",
	        "updatedAt": "2026-12-10T01:00:00Z",
	        "headRefOid": "9a2d5ef"
	      }
	    }
	  }
	}`)
	pulse, err := ParsePRPulseGraphQL(raw)
	if err != nil {
		t.Fatalf("ParsePRPulseGraphQL error: %v", err)
	}
	if pulse.NodeID != "PR_kwDO15" || pulse.Number != 15 || pulse.State != "open" || pulse.HeadSHA != "9a2d5ef" {
		t.Fatalf("unexpected pulse result: %+v", pulse)
	}
}
