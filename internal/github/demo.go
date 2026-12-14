package github

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const demoWebURL = "https://github.com/acme/storefront"

type demoPRState struct {
	number           int
	title            string
	body             string
	state            string
	draft            bool
	author           string
	headRef          string
	headSHA          string
	baseRef          string
	merged           bool
	mergedAt         string
	mergeSHA         string
	mergeable        string
	mergeStateStatus string
	reviewDecision   string
	additions        int
	deletions        int
	changedFiles     int
	updatedAt        string
}

type demoRerun struct {
	startedAt  time.Time
	failedOnly bool
}

// DemoClient serves an offline simulated GitHub API for acme/storefront.
type DemoClient struct {
	origin         time.Time
	mu             sync.Mutex
	prs            []demoPRState
	comments       map[int][]PRComment
	timeline       map[int][]PRTimelineItem
	viewedFiles    map[int]map[string]string
	labels         map[int][]PRLabel
	assignees      map[int][]string
	reviewRequests map[int][]string
	pendingReviews map[int]*PendingReview
	reactions      map[string]map[string]bool // subjectID -> content -> viewerReacted
	repoLabels     []PRLabel
	repoUsers      []RepoActor
	nextComment    int64
	reruns         map[int64]demoRerun
}

// NewDemoClient creates a DemoClient anchored at the given start time (defaults to now).
func NewDemoClient(started time.Time) *DemoClient {
	if started.IsZero() {
		started = time.Now().UTC()
	}
	origin := started.UTC().Truncate(time.Second)
	padSHA := func(short string) string {
		return short + "0e7d91c5a3b8f6240d17c9e2ab45f3068"
	}
	isoAgo := func(sec int) string {
		return demoISO(origin.Add(-time.Duration(sec) * time.Second))
	}
	prs := []demoPRState{
		{
			number: 15, title: "Add mobile Apple Pay button",
			body:  "Adds Apple Pay express checkout button on mobile cart & checkout pages.\n\n## Highlights\n\n- Renders Wallet button when `ApplePaySession.canMakePayments()` is true\n- Sends tokenized payment sheet payload to `CheckoutController#pay`\n\n| Metric | Before | This PR |\n| --- | --- | --- |\n| Mobile checkout steps | 4 | 2 |\n| JS bundle delta | 0 KB | +1.4 KB |\n\n<details>\n<summary>Testing notes</summary>\nVerified on iOS Simulator Safari 18 with sandbox merchant cert.\n</details>",
			state: "open", author: "mira", headRef: "apple-pay", headSHA: padSHA("9a2d5ef"), baseRef: "main",
			mergeable: "MERGEABLE", mergeStateStatus: "BEHIND", reviewDecision: "REVIEW_REQUIRED", additions: 42, deletions: 8, changedFiles: 2,
			updatedAt: isoAgo(75),
		},
		{
			number: 14, title: "Add gift cards to checkout",
			body:  "Supports applying gift card codes during checkout and tracks remaining balance.",
			state: "closed", merged: true, author: "mira", headRef: "gift-cards", headSHA: padSHA("c07a3de"), baseRef: "main",
			mergedAt: isoAgo(192), mergeSHA: padSHA("4f1c2ab"),
			mergeable: "UNKNOWN", mergeStateStatus: "UNKNOWN", reviewDecision: "APPROVED", additions: 118, deletions: 24, changedFiles: 3,
			updatedAt: isoAgo(192),
		},
		{
			number: 13, title: "Show order totals with tax",
			body:  "Computes VAT 21% line item and includes tax in order summary.\n\nNeeds conflict resolution against recent shipping cost rounding commit on `main`.",
			state: "open", author: "tomas", headRef: "order-totals", headSHA: padSHA("b83e01d"), baseRef: "main",
			mergeable: "CONFLICTING", mergeStateStatus: "DIRTY", reviewDecision: "CHANGES_REQUESTED", additions: 65, deletions: 19, changedFiles: 2,
			updatedAt: isoAgo(26 * 60),
		},
		{
			number: 11, title: "Bump rails from 8.1.1 to 8.1.2",
			body:  "Bumps [rails](https://github.com/rails/rails) from 8.1.1 to 8.1.2.",
			state: "closed", merged: true, author: "dependabot", headRef: "dependabot/bundler/rails-8.1.2", headSHA: padSHA("e2a94c7"), baseRef: "main",
			mergedAt: isoAgo(59 * 60), mergeSHA: padSHA("0d7b3e9"),
			mergeable: "UNKNOWN", reviewDecision: "APPROVED", additions: 4, deletions: 4, changedFiles: 1,
			updatedAt: isoAgo(59 * 60),
		},
		{
			number: 10, title: "Experimental GraphQL storefront API",
			body:  "Draft spike for storefront GraphQL schema.",
			state: "closed", author: "tomas", headRef: "graphql-api", headSHA: padSHA("dead001"), baseRef: "main",
			mergeable: "CONFLICTING", reviewDecision: "REVIEW_REQUIRED", additions: 210, deletions: 12, changedFiles: 2,
			updatedAt: isoAgo(160 * 60),
		},
	}
	comments := map[int][]PRComment{
		13: {
			{
				ID:        5001,
				ThreadID:  "PRRT_demo_5001",
				Path:      "app/models/order_total.rb",
				Side:      "RIGHT",
				Line:      16,
				StartSide: "RIGHT",
				StartLine: 14,
				Author:    "mira",
				Body:      "Should VAT apply to shipping as well or subtotal only?",
				CreatedAt: isoAgo(15 * 60),
			},
		},
	}
	timeline := map[int][]PRTimelineItem{
		15: {
			{
				Kind:      TimelineCommit,
				Actor:     "mira",
				State:     "running",
				CreatedAt: isoAgo(420),
				CommitSHA: "9a2d5ef",
				CommitMsg: "Add mobile Apple Pay stimulus controller",
			},
			{
				Kind:       TimelineLabeled,
				Actor:      "mira",
				CreatedAt:  isoAgo(360),
				LabelName:  "payments",
				LabelColor: "0e8a16",
			},
			{
				Kind:        TimelineReviewRequested,
				Actor:       "mira",
				CreatedAt:   isoAgo(300),
				TargetLogin: "tomas",
			},
			{
				Kind:      TimelineComment,
				ID:        "IC_demo_1501",
				Actor:     "tomas",
				ActorRole: "MEMBER",
				Body:      "Looks clean overall! Checked #14 and confirmed the cart container stays stable on iOS Safari.\n\n> Make sure fallback card button stays visible when `canMakePayments()` returns `false`.",
				CreatedAt: isoAgo(180),
			},
		},
		14: {
			{
				Kind:      TimelineCommit,
				Actor:     "mira",
				State:     "success",
				CreatedAt: isoAgo(260 * 60),
				CommitSHA: "c07a3de",
				CommitMsg: "Add gift cards to checkout",
			},
			{
				Kind:      TimelineReview,
				ID:        "PRR_demo_1401",
				Actor:     "tomas",
				ActorRole: "MEMBER",
				State:     "APPROVED",
				Body:      "LGTM! Balance deduction tests are thorough.",
				CreatedAt: isoAgo(210 * 60),
			},
			{
				Kind:      TimelineMerged,
				Actor:     "mira",
				CreatedAt: isoAgo(192),
				CommitSHA: "4f1c2ab",
			},
		},
		13: {
			{
				Kind:      TimelineCommit,
				Actor:     "tomas",
				State:     "failure",
				CreatedAt: isoAgo(35 * 60),
				CommitSHA: "b83e01d",
				CommitMsg: "Show order totals with tax",
			},
			{
				Kind:      TimelineReview,
				ID:        "PRR_demo_1301",
				Actor:     "mira",
				ActorRole: "OWNER",
				State:     "CHANGES_REQUESTED",
				Body:      "Please clarify shipping tax behavior and resolve the merge conflict with `main`.",
				CreatedAt: isoAgo(15 * 60),
				Comments:  comments[13],
			},
		},
	}
	viewedFiles := map[int]map[string]string{
		15: {
			"app/javascript/controllers/apple_pay_controller.js": "VIEWED",
			"app/views/checkouts/show.html.erb":                  "UNVIEWED",
		},
		13: {
			"app/models/order_total.rb":       "UNVIEWED",
			"spec/models/order_total_spec.rb": "UNVIEWED",
		},
	}
	repoLabels := []PRLabel{
		{ID: "LA_demo_payments", Name: "payments", Color: "0e8a16", Description: "Checkout payment methods"},
		{ID: "LA_demo_enhancement", Name: "enhancement", Color: "a2eeef", Description: "New user-facing feature"},
		{ID: "LA_demo_checkout", Name: "checkout", Color: "1d76db", Description: "Checkout flow"},
		{ID: "LA_demo_bug", Name: "bug", Color: "d73a4a", Description: "Calculation fix"},
		{ID: "LA_demo_rebase", Name: "needs-rebase", Color: "fbca04", Description: "Conflicts with main"},
		{ID: "LA_demo_maint", Name: "maintenance", Color: "cfd3d7", Description: "Routine update"},
	}
	repoUsers := []RepoActor{
		{ID: "U_demo_mira", Login: "mira", Name: "Mira Chen"},
		{ID: "U_demo_tomas", Login: "tomas", Name: "Tomas Novak"},
		{ID: "U_demo_elena", Login: "elena", Name: "Elena Rostova"},
	}
	labels := map[int][]PRLabel{
		15: {repoLabels[0], repoLabels[1]},
		14: {repoLabels[2]},
		13: {repoLabels[3], repoLabels[4]},
	}
	assignees := map[int][]string{
		15: {"mira"},
		14: {"mira"},
		13: {"tomas"},
	}
	reviewRequests := map[int][]string{
		15: {"tomas"},
	}
	return &DemoClient{
		origin:         origin,
		prs:            prs,
		comments:       comments,
		timeline:       timeline,
		viewedFiles:    viewedFiles,
		labels:         labels,
		assignees:      assignees,
		reviewRequests: reviewRequests,
		pendingReviews: make(map[int]*PendingReview),
		reactions:      make(map[string]map[string]bool),
		repoLabels:     repoLabels,
		repoUsers:      repoUsers,
		nextComment:    5002,
		reruns:         make(map[int64]demoRerun),
	}
}

// Get simulates GitHub API responses for demo mode.
func (d *DemoClient) Get(ctx context.Context, path, _ string) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	body, ok := d.Respond(path, time.Now().UTC())
	if !ok {
		return Response{StatusCode: http.StatusNotFound}, ErrNotFound
	}
	return Response{
		StatusCode: http.StatusOK,
		Body:       body,
	}, nil
}

// Post simulates GitHub REST POST requests (reviews and inline comments) in demo mode.
func (d *DemoClient) Post(ctx context.Context, path string, payload any) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	bare := strings.TrimLeft(strings.Split(path, "?")[0], "/")
	parts := strings.Split(bare, "/")
	// repos/{owner}/{repo}/pulls/{number}/reviews
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "reviews" {
		num, _ := strconv.Atoi(parts[4])
		raw, _ := json.Marshal(payload)
		var req struct {
			Event    string `json:"event"`
			Comments []struct {
				Path      string `json:"path"`
				Side      string `json:"side"`
				Line      int    `json:"line"`
				StartSide string `json:"start_side"`
				StartLine int    `json:"start_line"`
				Body      string `json:"body"`
			} `json:"comments"`
		}
		_ = json.Unmarshal(raw, &req)

		d.mu.Lock()
		defer d.mu.Unlock()
		for i := range d.prs {
			if d.prs[i].number == num {
				switch req.Event {
				case ReviewApprove:
					d.prs[i].reviewDecision = "APPROVED"
				case ReviewRequestChanges:
					d.prs[i].reviewDecision = "CHANGES_REQUESTED"
				}
				now := demoISO(time.Now().UTC())
				d.prs[i].updatedAt = now
				for _, c := range req.Comments {
					d.nextComment++
					side := c.Side
					if side == "" {
						side = "RIGHT"
					}
					d.comments[num] = append(d.comments[num], PRComment{
						ID:        d.nextComment,
						ThreadID:  fmt.Sprintf("PRRT_demo_%d", d.nextComment),
						Path:      c.Path,
						Side:      side,
						Line:      c.Line,
						StartSide: c.StartSide,
						StartLine: c.StartLine,
						Author:    "mira",
						Body:      c.Body,
						CreatedAt: now,
					})
				}
				return Response{StatusCode: http.StatusOK, Body: []byte(`{"id":1}`)}, nil
			}
		}
		return Response{StatusCode: http.StatusNotFound}, ErrNotFound
	}
	// repos/{owner}/{repo}/issues/{number}/comments
	if len(parts) == 6 && parts[3] == "issues" && parts[5] == "comments" {
		num, _ := strconv.Atoi(parts[4])
		raw, _ := json.Marshal(payload)
		var req struct {
			Body string `json:"body"`
		}
		_ = json.Unmarshal(raw, &req)
		d.mu.Lock()
		defer d.mu.Unlock()
		d.nextComment++
		now := demoISO(time.Now().UTC())
		d.timeline[num] = append(d.timeline[num], PRTimelineItem{
			Kind:      TimelineComment,
			ID:        fmt.Sprintf("IC_demo_%d", d.nextComment),
			Actor:     "mira",
			ActorRole: "OWNER",
			Body:      req.Body,
			CreatedAt: now,
		})
		for i := range d.prs {
			if d.prs[i].number == num {
				d.prs[i].updatedAt = now
			}
		}
		return Response{StatusCode: http.StatusCreated, Body: []byte(fmt.Sprintf(`{"id":%d}`, d.nextComment))}, nil
	}
	// repos/{owner}/{repo}/pulls/{number}/comments
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "comments" {
		num, _ := strconv.Atoi(parts[4])
		raw, _ := json.Marshal(payload)
		var req struct {
			Path      string `json:"path"`
			Side      string `json:"side"`
			Line      int    `json:"line"`
			StartSide string `json:"start_side"`
			StartLine int    `json:"start_line"`
			Body      string `json:"body"`
		}
		_ = json.Unmarshal(raw, &req)

		d.mu.Lock()
		defer d.mu.Unlock()
		d.nextComment++
		now := demoISO(time.Now().UTC())
		side := req.Side
		if side == "" {
			side = "RIGHT"
		}
		d.comments[num] = append(d.comments[num], PRComment{
			ID:        d.nextComment,
			ThreadID:  fmt.Sprintf("PRRT_demo_%d", d.nextComment),
			Path:      req.Path,
			Side:      side,
			Line:      req.Line,
			StartSide: req.StartSide,
			StartLine: req.StartLine,
			Author:    "mira",
			Body:      req.Body,
			CreatedAt: now,
		})
		return Response{StatusCode: http.StatusOK, Body: []byte(fmt.Sprintf(`{"id":%d}`, d.nextComment))}, nil
	}
	// repos/{owner}/{repo}/pulls/{number}/requested_reviewers
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "requested_reviewers" {
		num, _ := strconv.Atoi(parts[4])
		raw, _ := json.Marshal(payload)
		var req struct {
			Reviewers []string `json:"reviewers"`
		}
		_ = json.Unmarshal(raw, &req)
		d.mu.Lock()
		for _, login := range req.Reviewers {
			exists := false
			for _, cur := range d.reviewRequests[num] {
				if strings.EqualFold(cur, login) {
					exists = true
					break
				}
			}
			if !exists {
				d.reviewRequests[num] = append(d.reviewRequests[num], login)
			}
		}
		d.mu.Unlock()
		return Response{StatusCode: http.StatusCreated, Body: []byte(`{}`)}, nil
	}
	// repos/{owner}/{repo}/actions/runs/{run_id}/rerun[-failed-jobs]
	if len(parts) == 7 && parts[3] == "actions" && parts[4] == "runs" && (parts[6] == "rerun" || parts[6] == "rerun-failed-jobs") {
		runID, err := strconv.ParseInt(parts[5], 10, 64)
		if err != nil {
			return Response{StatusCode: http.StatusBadRequest}, fmt.Errorf("invalid run id")
		}
		if b, ok := demoBuildOfRun(runID); !ok && runID != 8999 {
			return Response{StatusCode: http.StatusNotFound}, ErrNotFound
		} else if ok && b.outcome == "running" {
			return Response{StatusCode: http.StatusConflict}, fmt.Errorf("run %d is already running", runID)
		}
		d.mu.Lock()
		if d.reruns == nil {
			d.reruns = make(map[int64]demoRerun)
		}
		d.reruns[runID] = demoRerun{
			startedAt:  time.Now().UTC(),
			failedOnly: parts[6] == "rerun-failed-jobs",
		}
		d.mu.Unlock()
		return Response{StatusCode: http.StatusCreated, Body: []byte(`{}`)}, nil
	}
	return Response{StatusCode: http.StatusNotFound}, ErrNotFound
}

// Delete simulates GitHub REST DELETE requests (e.g. removing requested reviewers) in demo mode.
func (d *DemoClient) Delete(ctx context.Context, path string, payload any) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	bare := strings.TrimLeft(strings.Split(path, "?")[0], "/")
	parts := strings.Split(bare, "/")
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "requested_reviewers" {
		num, _ := strconv.Atoi(parts[4])
		raw, _ := json.Marshal(payload)
		var req struct {
			Reviewers []string `json:"reviewers"`
		}
		_ = json.Unmarshal(raw, &req)
		removeSet := make(map[string]bool, len(req.Reviewers))
		for _, r := range req.Reviewers {
			removeSet[strings.ToLower(r)] = true
		}
		d.mu.Lock()
		var kept []string
		for _, cur := range d.reviewRequests[num] {
			if !removeSet[strings.ToLower(cur)] {
				kept = append(kept, cur)
			}
		}
		d.reviewRequests[num] = kept
		d.mu.Unlock()
		return Response{StatusCode: http.StatusOK, Body: []byte(`{}`)}, nil
	}
	return Response{StatusCode: http.StatusNotFound}, ErrNotFound
}

// Put simulates GitHub REST PUT requests (such as PR merge) in demo mode.
func (d *DemoClient) Put(ctx context.Context, path string, _ any) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	bare := strings.TrimLeft(strings.Split(path, "?")[0], "/")
	parts := strings.Split(bare, "/")
	// repos/{owner}/{repo}/pulls/{number}/merge
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "merge" {
		num, _ := strconv.Atoi(parts[4])
		d.mu.Lock()
		defer d.mu.Unlock()
		for i := range d.prs {
			if d.prs[i].number == num {
				if d.prs[i].mergeable == "CONFLICTING" {
					return Response{StatusCode: http.StatusMethodNotAllowed}, fmt.Errorf("GitHub HTTP 405: Pull Request is not mergeable")
				}
				now := time.Now().UTC()
				d.prs[i].state = "closed"
				d.prs[i].merged = true
				d.prs[i].mergedAt = demoISO(now)
				d.prs[i].mergeSHA = fmt.Sprintf("m%06d0e7d91c5a3b8f6240d17c9e2ab45f3068", num)
				d.prs[i].updatedAt = demoISO(now)
				return Response{StatusCode: http.StatusOK, Body: []byte(`{"merged":true}`)}, nil
			}
		}
		return Response{StatusCode: http.StatusNotFound}, ErrNotFound
	}
	// repos/{owner}/{repo}/pulls/{number}/update-branch
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "update-branch" {
		num, _ := strconv.Atoi(parts[4])
		d.mu.Lock()
		defer d.mu.Unlock()
		for i := range d.prs {
			if d.prs[i].number == num {
				if d.prs[i].state != "open" || d.prs[i].merged {
					return Response{StatusCode: http.StatusUnprocessableEntity}, fmt.Errorf("GitHub HTTP 422: Pull Request is not open")
				}
				if d.prs[i].mergeable == "CONFLICTING" {
					return Response{StatusCode: http.StatusUnprocessableEntity}, fmt.Errorf("GitHub HTTP 422: merge conflict between base and head")
				}
				now := time.Now().UTC()
				d.prs[i].mergeStateStatus = "CLEAN"
				d.prs[i].updatedAt = demoISO(now)
				return Response{StatusCode: http.StatusAccepted, Body: []byte(`{"message":"Updating pull request branch."}`)}, nil
			}
		}
		return Response{StatusCode: http.StatusNotFound}, ErrNotFound
	}
	return Response{StatusCode: http.StatusNotFound}, ErrNotFound
}

// MarkPRMergeable updates a demo PR's mergeable state after simulated conflict resolution push.
func (d *DemoClient) MarkPRMergeable(num int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.prs {
		if d.prs[i].number == num {
			d.prs[i].mergeable = "MERGEABLE"
			d.prs[i].mergeStateStatus = "CLEAN"
			d.prs[i].updatedAt = demoISO(time.Now().UTC())
		}
	}
}

// GraphQL simulates GitHub GraphQL PR queries and review thread mutations in demo mode.
func (d *DemoClient) GraphQL(ctx context.Context, query string, vars map[string]any) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	if strings.Contains(query, "assignableUsers") && strings.Contains(query, "labels(") {
		d.mu.Lock()
		lbs := append([]PRLabel(nil), d.repoLabels...)
		usrs := append([]RepoActor(nil), d.repoUsers...)
		d.mu.Unlock()
		lNodes := make([]map[string]any, 0, len(lbs))
		for _, l := range lbs {
			lNodes = append(lNodes, map[string]any{"id": l.ID, "name": l.Name, "color": l.Color, "description": l.Description})
		}
		uNodes := make([]map[string]any, 0, len(usrs))
		for _, u := range usrs {
			uNodes = append(uNodes, map[string]any{"id": u.ID, "login": u.Login, "name": u.Name})
		}
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"repository": map[string]any{
					"labels":          map[string]any{"nodes": lNodes},
					"assignableUsers": map[string]any{"nodes": uNodes},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "updatePullRequest") && strings.Contains(query, "labelIds") {
		prID, _ := vars["pullRequestId"].(string)
		num, _ := strconv.Atoi(strings.TrimPrefix(prID, "PR_demo_"))
		wantIDs := toStringSlice(vars["labelIds"])
		idSet := make(map[string]bool, len(wantIDs))
		for _, id := range wantIDs {
			idSet[id] = true
		}
		d.mu.Lock()
		var next []PRLabel
		for _, l := range d.repoLabels {
			if idSet[l.ID] {
				next = append(next, l)
			}
		}
		d.labels[num] = next
		d.mu.Unlock()
		lNodes := make([]map[string]any, 0, len(next))
		for _, l := range next {
			lNodes = append(lNodes, map[string]any{"id": l.ID, "name": l.Name, "color": l.Color, "description": l.Description})
		}
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"updatePullRequest": map[string]any{
					"pullRequest": map[string]any{
						"id":     prID,
						"labels": map[string]any{"nodes": lNodes},
					},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "updatePullRequest") && strings.Contains(query, "assigneeIds") {
		prID, _ := vars["pullRequestId"].(string)
		num, _ := strconv.Atoi(strings.TrimPrefix(prID, "PR_demo_"))
		wantIDs := toStringSlice(vars["assigneeIds"])
		idSet := make(map[string]bool, len(wantIDs))
		for _, id := range wantIDs {
			idSet[id] = true
		}
		d.mu.Lock()
		var next []string
		var aNodes []map[string]any
		for _, u := range d.repoUsers {
			if idSet[u.ID] {
				next = append(next, u.Login)
				aNodes = append(aNodes, map[string]any{"id": u.ID, "login": u.Login})
			}
		}
		d.assignees[num] = next
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"updatePullRequest": map[string]any{
					"pullRequest": map[string]any{
						"id":        prID,
						"assignees": map[string]any{"nodes": aNodes},
					},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "addReaction") || strings.Contains(query, "removeReaction") {
		add := strings.Contains(query, "addReaction") && !strings.Contains(query, "removeReaction")
		subjectID, _ := vars["subjectId"].(string)
		content, _ := vars["content"].(string)
		d.mu.Lock()
		if d.reactions[subjectID] == nil {
			d.reactions[subjectID] = make(map[string]bool)
		}
		if add {
			d.reactions[subjectID][content] = true
		} else {
			delete(d.reactions[subjectID], content)
		}
		groups := d.demoReactionGroupsLocked(subjectID)
		d.mu.Unlock()
		key := "removeReaction"
		if add {
			key = "addReaction"
		}
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				key: map[string]any{"reactionGroups": groups},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "updateIssueComment") || strings.Contains(query, "updatePullRequestReviewComment") || strings.Contains(query, "updatePullRequestReview") {
		id, _ := vars["id"].(string)
		body, _ := vars["body"].(string)
		d.mu.Lock()
		for num := range d.timeline {
			for i := range d.timeline[num] {
				if d.timeline[num][i].ID == id {
					d.timeline[num][i].Body = body
				}
			}
		}
		for num := range d.comments {
			for i := range d.comments[num] {
				if d.comments[num][i].NodeID == id || fmt.Sprintf("PRRC_demo_%d", d.comments[num][i].ID) == id {
					d.comments[num][i].Body = body
				}
			}
		}
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{"data": map[string]any{"ok": true}})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "deleteIssueComment") || strings.Contains(query, "deletePullRequestReviewComment") {
		id, _ := vars["id"].(string)
		d.mu.Lock()
		for num := range d.timeline {
			var kept []PRTimelineItem
			for _, it := range d.timeline[num] {
				if it.ID != id {
					kept = append(kept, it)
				}
			}
			d.timeline[num] = kept
		}
		for num := range d.comments {
			var kept []PRComment
			for _, c := range d.comments[num] {
				if c.NodeID != id && fmt.Sprintf("PRRC_demo_%d", c.ID) != id {
					kept = append(kept, c)
				}
			}
			d.comments[num] = kept
		}
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{"data": map[string]any{"deleteComment": map[string]any{"clientMutationId": "demo"}}})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "addPullRequestReview(") {
		prID, _ := vars["prId"].(string)
		num, _ := strconv.Atoi(strings.TrimPrefix(prID, "PR_demo_"))
		ev, _ := vars["event"].(string)
		body, _ := vars["body"].(string)
		d.mu.Lock()
		revID := fmt.Sprintf("PRR_demo_pending_%d", num)
		state := "PENDING"
		if ev != "" {
			state = ev
			for i := range d.prs {
				if d.prs[i].number == num {
					switch ev {
					case ReviewApprove:
						d.prs[i].reviewDecision = "APPROVED"
					case ReviewRequestChanges:
						d.prs[i].reviewDecision = "CHANGES_REQUESTED"
					}
					d.prs[i].updatedAt = demoISO(time.Now().UTC())
				}
			}
			d.timeline[num] = append(d.timeline[num], PRTimelineItem{
				Kind:      TimelineReview,
				ID:        fmt.Sprintf("PRR_demo_%d", d.nextComment+1),
				Actor:     "mira",
				ActorRole: "OWNER",
				Body:      body,
				State:     evToState(ev),
				CreatedAt: demoISO(time.Now().UTC()),
			})
			d.nextComment++
		} else {
			d.pendingReviews[num] = &PendingReview{ID: revID, Body: body}
		}
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"addPullRequestReview": map[string]any{
					"pullRequestReview": map[string]any{"id": revID, "state": state, "body": body},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "addPullRequestReviewThread(") {
		prID, _ := vars["prId"].(string)
		revID, _ := vars["reviewId"].(string)
		num, _ := strconv.Atoi(strings.TrimPrefix(prID, "PR_demo_"))
		if num == 0 && revID != "" {
			num, _ = strconv.Atoi(strings.TrimPrefix(revID, "PRR_demo_pending_"))
		}
		pathStr, _ := vars["path"].(string)
		body, _ := vars["body"].(string)
		side, _ := vars["side"].(string)
		if side == "" {
			side = "RIGHT"
		}
		line := toInt(vars["line"])
		startLine := toInt(vars["startLine"])
		startSide, _ := vars["startSide"].(string)
		d.mu.Lock()
		d.nextComment++
		if revID == "" {
			revID = fmt.Sprintf("PRR_demo_pending_%d", num)
		}
		if d.pendingReviews[num] == nil {
			d.pendingReviews[num] = &PendingReview{ID: revID}
		}
		thID := fmt.Sprintf("PRRT_demo_%d", d.nextComment)
		now := demoISO(time.Now().UTC())
		d.comments[num] = append(d.comments[num], PRComment{
			ID:              d.nextComment,
			NodeID:          fmt.Sprintf("PRRC_demo_%d", d.nextComment),
			ThreadID:        thID,
			PendingReviewID: revID,
			State:           "PENDING",
			SubjectType:     "LINE",
			Path:            pathStr,
			Side:            side,
			Line:            line,
			StartSide:       startSide,
			StartLine:       startLine,
			Author:          "mira",
			Body:            body,
			CreatedAt:       now,
			Draft:           true,
			ViewerDidAuthor: true,
			ViewerCanUpdate: true,
			ViewerCanDelete: true,
			ViewerCanReact:  true,
		})
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"addPullRequestReviewThread": map[string]any{
					"thread": map[string]any{"id": thID},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "submitPullRequestReview(") {
		revID, _ := vars["reviewId"].(string)
		ev, _ := vars["event"].(string)
		body, _ := vars["body"].(string)
		num, _ := strconv.Atoi(strings.TrimPrefix(revID, "PRR_demo_pending_"))
		d.mu.Lock()
		var published []PRComment
		for i := range d.comments[num] {
			if d.comments[num][i].PendingReviewID == revID || d.comments[num][i].State == "PENDING" {
				d.comments[num][i].State = "SUBMITTED"
				d.comments[num][i].Draft = false
				d.comments[num][i].PendingReviewID = ""
				published = append(published, d.comments[num][i])
			}
		}
		delete(d.pendingReviews, num)
		for i := range d.prs {
			if d.prs[i].number == num {
				switch ev {
				case ReviewApprove:
					d.prs[i].reviewDecision = "APPROVED"
				case ReviewRequestChanges:
					d.prs[i].reviewDecision = "CHANGES_REQUESTED"
				}
				d.prs[i].updatedAt = demoISO(time.Now().UTC())
			}
		}
		d.timeline[num] = append(d.timeline[num], PRTimelineItem{
			Kind:      TimelineReview,
			ID:        fmt.Sprintf("PRR_demo_%d", d.nextComment+1),
			Actor:     "mira",
			ActorRole: "OWNER",
			Body:      body,
			State:     evToState(ev),
			CreatedAt: demoISO(time.Now().UTC()),
			Comments:  published,
		})
		d.nextComment++
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"submitPullRequestReview": map[string]any{
					"pullRequestReview": map[string]any{"id": revID, "state": evToState(ev), "body": body},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "deletePullRequestReview(") {
		revID, _ := vars["reviewId"].(string)
		num, _ := strconv.Atoi(strings.TrimPrefix(revID, "PRR_demo_pending_"))
		d.mu.Lock()
		delete(d.pendingReviews, num)
		var kept []PRComment
		for _, c := range d.comments[num] {
			if c.PendingReviewID != revID && c.State != "PENDING" {
				kept = append(kept, c)
			}
		}
		d.comments[num] = kept
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"deletePullRequestReview": map[string]any{
					"pullRequestReview": map[string]any{"id": revID, "state": "DISMISSED"},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "unresolveReviewThread") || strings.Contains(query, "resolveReviewThread") {
		resolve := !strings.Contains(query, "unresolveReviewThread")
		threadID, _ := vars["threadId"].(string)
		d.mu.Lock()
		found := false
		for num := range d.comments {
			for i := range d.comments[num] {
				if d.comments[num][i].ThreadID == threadID {
					d.comments[num][i].Resolved = resolve
					found = true
				}
			}
		}
		d.mu.Unlock()
		if !found {
			return Response{StatusCode: http.StatusNotFound}, fmt.Errorf("review thread %q not found", threadID)
		}
		key := "resolveReviewThread"
		if !resolve {
			key = "unresolveReviewThread"
		}
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				key: map[string]any{
					"thread": map[string]any{
						"id":         threadID,
						"isResolved": resolve,
					},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "addPullRequestReviewThreadReply") {
		threadID, _ := vars["threadId"].(string)
		revID, _ := vars["reviewId"].(string)
		body, _ := vars["body"].(string)
		d.mu.Lock()
		defer d.mu.Unlock()
		var base PRComment
		foundNum := 0
		for num, list := range d.comments {
			for _, c := range list {
				if c.ThreadID == threadID {
					base = c
					foundNum = num
					break
				}
			}
			if foundNum > 0 {
				break
			}
		}
		if foundNum == 0 {
			return Response{StatusCode: http.StatusNotFound}, fmt.Errorf("review thread %q not found", threadID)
		}
		d.nextComment++
		now := demoISO(time.Now().UTC())
		state := "SUBMITTED"
		isDraft := false
		if revID != "" {
			state = "PENDING"
			isDraft = true
		}
		reply := PRComment{
			ID:              d.nextComment,
			NodeID:          fmt.Sprintf("PRRC_demo_%d", d.nextComment),
			ThreadID:        threadID,
			PendingReviewID: revID,
			State:           state,
			Resolved:        base.Resolved,
			Path:            base.Path,
			Side:            base.Side,
			Line:            base.Line,
			StartSide:       base.StartSide,
			StartLine:       base.StartLine,
			Author:          "mira",
			Body:            body,
			CreatedAt:       now,
			Draft:           isDraft,
			ViewerDidAuthor: true,
			ViewerCanUpdate: true,
			ViewerCanDelete: true,
			ViewerCanReact:  true,
		}
		d.comments[foundNum] = append(d.comments[foundNum], reply)
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"addPullRequestReviewThreadReply": map[string]any{
					"comment": map[string]any{
						"fullDatabaseId": fmt.Sprintf("%d", reply.ID),
						"body":           reply.Body,
						"createdAt":      reply.CreatedAt,
						"author":         map[string]any{"login": reply.Author},
					},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "markPullRequestReadyForReview") || strings.Contains(query, "convertPullRequestToDraft") {
		prID, _ := vars["pullRequestId"].(string)
		toDraft := strings.Contains(query, "convertPullRequestToDraft")
		num, _ := strconv.Atoi(strings.TrimPrefix(prID, "PR_demo_"))
		d.mu.Lock()
		defer d.mu.Unlock()
		found := false
		for i := range d.prs {
			if d.prs[i].number == num {
				d.prs[i].draft = toDraft
				d.prs[i].updatedAt = demoISO(time.Now().UTC())
				found = true
				break
			}
		}
		if !found {
			return Response{StatusCode: http.StatusNotFound}, fmt.Errorf("pull request %q not found", prID)
		}
		key := "markPullRequestReadyForReview"
		if toDraft {
			key = "convertPullRequestToDraft"
		}
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				key: map[string]any{
					"pullRequest": map[string]any{
						"id":      prID,
						"isDraft": toDraft,
					},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "markFileAsViewed") || strings.Contains(query, "unmarkFileAsViewed") {
		prID, _ := vars["pullRequestId"].(string)
		path, _ := vars["path"].(string)
		viewed := strings.Contains(query, "markFileAsViewed") && !strings.Contains(query, "unmarkFileAsViewed")
		num, _ := strconv.Atoi(strings.TrimPrefix(prID, "PR_demo_"))
		d.mu.Lock()
		if d.viewedFiles == nil {
			d.viewedFiles = make(map[int]map[string]string)
		}
		if d.viewedFiles[num] == nil {
			d.viewedFiles[num] = make(map[string]string)
		}
		if viewed {
			d.viewedFiles[num][path] = "VIEWED"
		} else {
			d.viewedFiles[num][path] = "UNVIEWED"
		}
		d.mu.Unlock()
		key := "markFileAsViewed"
		if !viewed {
			key = "unmarkFileAsViewed"
		}
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				key: map[string]any{
					"pullRequest": map[string]any{"id": prID},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	if strings.Contains(query, "timelineItems") {
		var prNum int
		switch v := vars["number"].(type) {
		case int:
			prNum = v
		case int64:
			prNum = int(v)
		case float64:
			prNum = int(v)
		}
		return d.prDetailGraphQLJSON(prNum)
	}
	if strings.Contains(query, "reviewThreads") {
		var prNum int
		switch v := vars["number"].(type) {
		case int:
			prNum = v
		case int64:
			prNum = int(v)
		case float64:
			prNum = int(v)
		}
		d.mu.Lock()
		list := append([]PRComment(nil), d.comments[prNum]...)
		nodes := d.buildDemoThreadNodesLocked(list)
		d.mu.Unlock()
		raw, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"repository": map[string]any{
					"pullRequest": map[string]any{
						"reviewThreads": map[string]any{
							"nodes": nodes,
						},
					},
				},
			},
		})
		return Response{StatusCode: http.StatusOK, Body: raw}, nil
	}
	d.mu.Lock()
	prs := append([]demoPRState(nil), d.prs...)
	d.mu.Unlock()

	nodes := make([]map[string]any, 0, len(prs))
	for _, p := range prs {
		gqlState := "OPEN"
		if p.merged {
			gqlState = "MERGED"
		} else if p.state == "closed" {
			gqlState = "CLOSED"
		}
		var mergedAt any
		if p.mergedAt != "" {
			mergedAt = p.mergedAt
		}
		var mergeCommit any
		if p.mergeSHA != "" {
			mergeCommit = map[string]any{"oid": p.mergeSHA}
		}
		nodes = append(nodes, map[string]any{
			"number":              p.number,
			"title":               p.title,
			"body":                p.body,
			"state":               gqlState,
			"isDraft":             p.draft,
			"url":                 fmt.Sprintf("%s/pull/%d", demoWebURL, p.number),
			"updatedAt":           p.updatedAt,
			"mergedAt":            mergedAt,
			"mergeable":           p.mergeable,
			"mergeStateStatus":    p.mergeStateStatus,
			"reviewDecision":      p.reviewDecision,
			"additions":           p.additions,
			"deletions":           p.deletions,
			"changedFiles":        p.changedFiles,
			"isCrossRepository":   false,
			"maintainerCanModify": true,
			"headRepository":      map[string]any{"nameWithOwner": "acme/storefront"},
			"author":              map[string]any{"login": p.author},
			"headRefName":         p.headRef,
			"headRefOid":          p.headSHA,
			"baseRefName":         p.baseRef,
			"mergeCommit":         mergeCommit,
		})
	}
	raw, _ := json.Marshal(map[string]any{
		"data": map[string]any{
			"repository": map[string]any{
				"mergeCommitAllowed": true,
				"squashMergeAllowed": true,
				"rebaseMergeAllowed": true,
				"pullRequests": map[string]any{
					"nodes": nodes,
				},
			},
		},
	})
	return Response{StatusCode: http.StatusOK, Body: raw}, nil
}

func (d *DemoClient) demoReactionGroupsLocked(subjectID string) []map[string]any {
	cur := d.reactions[subjectID]
	var out []map[string]any
	for _, opt := range ReactionOptions {
		cnt := 0
		reacted := cur != nil && cur[opt.Content]
		if reacted {
			cnt = 1
		}
		out = append(out, map[string]any{
			"content":          opt.Content,
			"viewerHasReacted": reacted,
			"reactors":         map[string]any{"totalCount": cnt},
		})
	}
	return out
}

func toStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	}
	return nil
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

func evToState(ev string) string {
	switch ev {
	case ReviewApprove:
		return "APPROVED"
	case ReviewRequestChanges:
		return "CHANGES_REQUESTED"
	default:
		return "COMMENTED"
	}
}

func (d *DemoClient) buildDemoThreadNodesLocked(list []PRComment) []map[string]any {
	var order []string
	grouped := make(map[string][]PRComment)
	for _, c := range list {
		thID := c.ThreadID
		if thID == "" {
			thID = fmt.Sprintf("PRRT_demo_%d", c.ID)
		}
		if _, ok := grouped[thID]; !ok {
			order = append(order, thID)
		}
		grouped[thID] = append(grouped[thID], c)
	}
	nodes := make([]map[string]any, 0, len(order))
	for _, thID := range order {
		cs := grouped[thID]
		first := cs[0]
		commentNodes := make([]map[string]any, 0, len(cs))
		for _, c := range cs {
			nodeID := c.NodeID
			if nodeID == "" {
				nodeID = fmt.Sprintf("PRRC_demo_%d", c.ID)
			}
			state := c.State
			if state == "" {
				if c.Draft {
					state = "PENDING"
				} else {
					state = "SUBMITTED"
				}
			}
			var revObj any
			if c.PendingReviewID != "" {
				revObj = map[string]any{"id": c.PendingReviewID}
			}
			isMine := c.Author == "mira"
			commentNodes = append(commentNodes, map[string]any{
				"id":                nodeID,
				"fullDatabaseId":    fmt.Sprintf("%d", c.ID),
				"state":             state,
				"pullRequestReview": revObj,
				"viewerDidAuthor":   isMine,
				"viewerCanUpdate":   isMine,
				"viewerCanDelete":   isMine,
				"viewerCanReact":    true,
				"reactionGroups":    d.demoReactionGroupsLocked(nodeID),
				"body":              c.Body,
				"createdAt":         c.CreatedAt,
				"author":            map[string]any{"login": c.Author},
			})
		}
		subj := first.SubjectType
		if subj == "" {
			subj = "LINE"
		}
		nodes = append(nodes, map[string]any{
			"id":                thID,
			"isResolved":        first.Resolved,
			"subjectType":       subj,
			"path":              first.Path,
			"line":              first.Line,
			"originalLine":      first.Line,
			"diffSide":          first.Side,
			"startLine":         first.StartLine,
			"originalStartLine": first.StartLine,
			"startDiffSide":     first.StartSide,
			"comments": map[string]any{
				"nodes": commentNodes,
			},
		})
	}
	return nodes
}

func (d *DemoClient) prDetailGraphQLJSON(prNum int) (Response, error) {
	d.mu.Lock()
	var pr demoPRState
	found := false
	for _, candidate := range d.prs {
		if candidate.number == prNum {
			pr = candidate
			found = true
			break
		}
	}
	comments := append([]PRComment(nil), d.comments[prNum]...)
	timeline := append([]PRTimelineItem(nil), d.timeline[prNum]...)
	viewed := make(map[string]string, len(d.viewedFiles[prNum]))
	for k, v := range d.viewedFiles[prNum] {
		viewed[k] = v
	}
	prLabels := append([]PRLabel(nil), d.labels[prNum]...)
	prAssignees := append([]string(nil), d.assignees[prNum]...)
	prReqReviewers := append([]string(nil), d.reviewRequests[prNum]...)
	var pendingNodes []map[string]any
	if prRev := d.pendingReviews[prNum]; prRev != nil {
		pendingNodes = append(pendingNodes, map[string]any{
			"id":    prRev.ID,
			"state": "PENDING",
			"body":  prRev.Body,
		})
	}
	prID := fmt.Sprintf("PR_demo_%d", prNum)
	prBodyReactions := d.demoReactionGroupsLocked(prID)
	threadNodes := d.buildDemoThreadNodesLocked(comments)

	tlNodes := make([]map[string]any, 0, len(timeline))
	for _, it := range timeline {
		switch it.Kind {
		case TimelineComment:
			isMine := it.Actor == "mira"
			tlNodes = append(tlNodes, map[string]any{
				"__typename":        "IssueComment",
				"id":                it.ID,
				"author":            map[string]any{"login": it.Actor},
				"authorAssociation": it.ActorRole,
				"body":              it.Body,
				"createdAt":         it.CreatedAt,
				"viewerDidAuthor":   isMine,
				"viewerCanUpdate":   isMine,
				"viewerCanDelete":   isMine,
				"viewerCanReact":    true,
				"reactionGroups":    d.demoReactionGroupsLocked(it.ID),
			})
		case TimelineReview:
			var rComments []map[string]any
			for _, rc := range it.Comments {
				rComments = append(rComments, map[string]any{
					"fullDatabaseId":    fmt.Sprintf("%d", rc.ID),
					"path":              rc.Path,
					"line":              rc.Line,
					"originalLine":      rc.Line,
					"startLine":         rc.StartLine,
					"originalStartLine": rc.StartLine,
					"body":              rc.Body,
					"createdAt":         rc.CreatedAt,
					"author":            map[string]any{"login": rc.Author},
				})
			}
			isMine := it.Actor == "mira"
			tlNodes = append(tlNodes, map[string]any{
				"__typename":        "PullRequestReview",
				"id":                it.ID,
				"author":            map[string]any{"login": it.Actor},
				"authorAssociation": it.ActorRole,
				"body":              it.Body,
				"state":             it.State,
				"createdAt":         it.CreatedAt,
				"viewerDidAuthor":   isMine,
				"viewerCanUpdate":   isMine,
				"viewerCanDelete":   false,
				"viewerCanReact":    true,
				"reactionGroups":    d.demoReactionGroupsLocked(it.ID),
				"comments":          map[string]any{"nodes": rComments},
			})
		case TimelineCommit:
			rollup := "PENDING"
			switch it.State {
			case "success":
				rollup = "SUCCESS"
			case "failure":
				rollup = "FAILURE"
			}
			tlNodes = append(tlNodes, map[string]any{
				"__typename": "PullRequestCommit",
				"commit": map[string]any{
					"oid":               pr.headSHA,
					"abbreviatedOid":    it.CommitSHA,
					"messageHeadline":   it.CommitMsg,
					"committedDate":     it.CreatedAt,
					"author":            map[string]any{"name": it.Actor, "user": map[string]any{"login": it.Actor}},
					"statusCheckRollup": map[string]any{"state": rollup},
				},
			})
		case TimelineLabeled:
			tlNodes = append(tlNodes, map[string]any{
				"__typename": "LabeledEvent",
				"actor":      map[string]any{"login": it.Actor},
				"createdAt":  it.CreatedAt,
				"label":      map[string]any{"name": it.LabelName, "color": it.LabelColor},
			})
		case TimelineReadyForReview:
			tlNodes = append(tlNodes, map[string]any{
				"__typename": "ReadyForReviewEvent",
				"actor":      map[string]any{"login": it.Actor},
				"createdAt":  it.CreatedAt,
			})
		case TimelineConvertedToDraft:
			tlNodes = append(tlNodes, map[string]any{
				"__typename": "ConvertToDraftEvent",
				"actor":      map[string]any{"login": it.Actor},
				"createdAt":  it.CreatedAt,
			})
		case TimelineMerged:
			tlNodes = append(tlNodes, map[string]any{
				"__typename": "MergedEvent",
				"actor":      map[string]any{"login": it.Actor},
				"createdAt":  it.CreatedAt,
				"commit":     map[string]any{"abbreviatedOid": it.CommitSHA},
			})
		case TimelineClosed:
			tlNodes = append(tlNodes, map[string]any{
				"__typename": "ClosedEvent",
				"actor":      map[string]any{"login": it.Actor},
				"createdAt":  it.CreatedAt,
			})
		case TimelineReopened:
			tlNodes = append(tlNodes, map[string]any{
				"__typename": "ReopenedEvent",
				"actor":      map[string]any{"login": it.Actor},
				"createdAt":  it.CreatedAt,
			})
		case TimelineReviewRequested:
			tlNodes = append(tlNodes, map[string]any{
				"__typename":        "ReviewRequestedEvent",
				"actor":             map[string]any{"login": it.Actor},
				"createdAt":         it.CreatedAt,
				"requestedReviewer": map[string]any{"__typename": "User", "login": it.TargetLogin},
			})
		}
	}
	d.mu.Unlock()
	if !found {
		return Response{StatusCode: http.StatusNotFound}, fmt.Errorf("pull request #%d not found", prNum)
	}

	var labels []map[string]any
	for _, lb := range prLabels {
		labels = append(labels, map[string]any{"id": lb.ID, "name": lb.Name, "color": lb.Color, "description": lb.Description})
	}
	var assignees []map[string]any
	for _, a := range prAssignees {
		assignees = append(assignees, map[string]any{"login": a})
	}
	var reviewRequests []map[string]any
	for _, rr := range prReqReviewers {
		reviewRequests = append(reviewRequests, map[string]any{"requestedReviewer": map[string]any{"__typename": "User", "login": rr}})
	}
	var latestReviews []map[string]any
	var linkedIssues []map[string]any
	milestone := map[string]any{"title": "v2.4 Checkout"}

	switch prNum {
	case 15:
		linkedIssues = []map[string]any{
			{"number": 412, "title": "Support Apple Pay on mobile checkout", "state": "OPEN", "url": demoWebURL + "/issues/412"},
		}
	case 14:
		latestReviews = []map[string]any{{"author": map[string]any{"login": "tomas"}, "state": "APPROVED"}}
		linkedIssues = []map[string]any{
			{"number": 398, "title": "Gift card balance redemption", "state": "CLOSED", "url": demoWebURL + "/issues/398"},
		}
	case 13:
		latestReviews = []map[string]any{{"author": map[string]any{"login": "mira"}, "state": "CHANGES_REQUESTED"}}
	}

	var fileNodes []map[string]any
	for path, state := range viewed {
		fileNodes = append(fileNodes, map[string]any{"path": path, "viewerViewedState": state})
	}

	commitCheck := "PENDING"
	if pr.merged || pr.number == 11 {
		commitCheck = "SUCCESS"
	} else if pr.number == 13 {
		commitCheck = "FAILURE"
	}
	shortSHA := pr.headSHA
	if len(shortSHA) > 7 {
		shortSHA = shortSHA[:7]
	}
	commitNodes := []map[string]any{
		{
			"commit": map[string]any{
				"oid":               pr.headSHA,
				"abbreviatedOid":    shortSHA,
				"messageHeadline":   pr.title,
				"committedDate":     pr.updatedAt,
				"author":            map[string]any{"name": pr.author, "user": map[string]any{"login": pr.author}},
				"statusCheckRollup": map[string]any{"state": commitCheck},
			},
		},
	}

	raw, _ := json.Marshal(map[string]any{
		"data": map[string]any{
			"repository": map[string]any{
				"pullRequest": map[string]any{
					"id":                      prID,
					"number":                  pr.number,
					"updatedAt":               pr.updatedAt,
					"headRefOid":              pr.headSHA,
					"authorAssociation":       "OWNER",
					"viewerCanReact":          true,
					"reactionGroups":          prBodyReactions,
					"pendingReviews":          map[string]any{"nodes": pendingNodes},
					"assignees":               map[string]any{"nodes": assignees},
					"labels":                  map[string]any{"nodes": labels},
					"milestone":               milestone,
					"closingIssuesReferences": map[string]any{"nodes": linkedIssues},
					"reviewRequests":          map[string]any{"nodes": reviewRequests},
					"latestReviews":           map[string]any{"nodes": latestReviews},
					"commits":                 map[string]any{"nodes": commitNodes},
					"files":                   map[string]any{"nodes": fileNodes},
					"reviewThreads":           map[string]any{"nodes": threadNodes},
					"timelineItems":           map[string]any{"nodes": tlNodes},
				},
			},
		},
	})
	return Response{StatusCode: http.StatusOK, Body: raw}, nil
}

type demoBuild struct {
	number     int
	title      string
	branch     string
	sha        string
	actor      string
	event      string
	outcome    string
	startedAgo int
	pace       float64
}

var demoBuilds = []demoBuild{
	{15, "Add mobile Apple Pay button", "apple-pay", "9a2d5ef", "mira", "pull_request", "running", 75, 0.98},
	{14, "Add gift cards to checkout", "main", "4f1c2ab", "mira", "push", "running", 192, 1.03},
	{13, "Show order totals with tax", "order-totals", "b83e01d", "tomas", "pull_request", "failure", 26 * 60, 1.0},
	{12, "Fix rounding in shipping costs", "main", "0d7b3e9", "mira", "push", "success", 58 * 60, 0.97},
	{11, "Bump rails from 8.1.1 to 8.1.2", "dependabot/bundler/rails-8.1.2", "e2a94c7", "dependabot", "pull_request", "success", 71 * 60, 1.02},
	{10, "Send a receipt when an order ships", "main", "7c22f0e", "tomas", "push", "success", 128 * 60, 1.07},
	{9, "Show stock levels on the product page", "main", "a91d04c", "mira", "push", "cancelled", 135 * 60, 1.0},
	{8, "Let customers edit their address", "main", "51be7f2", "tomas", "push", "success", 181 * 60, 0.93},
	{7, "Add gift cards to checkout", "gift-cards", "c07a3de", "mira", "pull_request", "success", 240 * 60, 1.0},
	{6, "Speed up the product search", "main", "9e44b10", "mira", "push", "success", 302 * 60, 1.14},
	{5, "Move the cart to Turbo frames", "main", "d2f6a85", "tomas", "push", "failure", 365 * 60, 1.0},
	{4, "Remember the last shipping method", "main", "68c1e3b", "tomas", "push", "success", 384 * 60, 1.01},
	{3, "Round prices in the cart the same way", "main", "f3a0c97", "mira", "push", "success", 480 * 60, 0.9},
	{2, "Upgrade to Ruby 4.0", "main", "17d5b6e", "tomas", "push", "success", 545 * 60, 1.09},
	{1, "Translate the checkout into Dutch", "main", "be82f41", "mira", "push", "success", 660 * 60, 0.98},
}

func demoBuildOfRun(runID int64) (demoBuild, bool) {
	for _, b := range demoBuilds {
		if runID == int64(9000+b.number*2) || runID == int64(9001+b.number*2) {
			return b, true
		}
	}
	return demoBuild{}, false
}

func (d *DemoClient) startOf(b demoBuild) time.Time {
	return d.origin.Add(-time.Duration(b.startedAgo) * time.Second)
}

func (d *DemoClient) elapsedOf(b demoBuild, now time.Time) float64 {
	if b.outcome == "running" {
		return now.Sub(d.startOf(b)).Seconds()
	}
	return 1e9
}

type demoStep struct {
	name    string
	start   float64
	end     float64
	outcome string
}

type demoJob struct {
	id      int64
	name    string
	created float64
	start   float64
	end     float64
	outcome string
	steps   []demoStep
}

type stepSpec struct {
	name    string
	seconds int
}

func buildSteps(job demoJob, before []stepSpec, work string, afterWork, post []string) []demoStep {
	var steps []demoStep
	at := job.start
	for _, b := range before {
		steps = append(steps, demoStep{name: b.name, start: at, end: at + float64(b.seconds), outcome: "success"})
		at += float64(b.seconds)
	}
	tail := float64(len(post))
	workEnd := max(at+1, job.end-tail-float64(len(afterWork)))
	failed := job.outcome == "failure"
	cancelled := job.outcome == "cancelled"
	workOutcome := "success"
	if failed {
		workOutcome = "failure"
	} else if cancelled {
		workOutcome = "cancelled"
	}
	steps = append(steps, demoStep{name: work, start: at, end: workEnd, outcome: workOutcome})
	at = workEnd
	for _, name := range afterWork {
		runs := !failed && !cancelled
		dur := 0.0
		out := "skipped"
		if runs {
			dur = 1
			out = "success"
		}
		steps = append(steps, demoStep{name: name, start: at, end: at + dur, outcome: out})
		at += dur
	}
	for _, name := range post {
		end := min(at+1, job.end)
		steps = append(steps, demoStep{name: name, start: at, end: end, outcome: "success"})
		at = end
	}
	return steps
}

func demoPlan(b demoBuild, linting bool) []demoJob {
	p := b.pace
	run := int64(9000 + b.number*2)
	if linting {
		run++
	}
	failed := b.outcome == "failure"
	cancelled := b.outcome == "cancelled"
	var jobs []demoJob
	add := func(name string, start, seconds float64, outcome string) int {
		end := start + seconds
		if cancelled {
			end = min(end, 95.0)
			outcome = "cancelled"
		}
		jobs = append(jobs, demoJob{
			id:      run*10 + int64(len(jobs)) + 1,
			name:    name,
			created: max(0.0, start-3),
			start:   start,
			end:     end,
			outcome: outcome,
		})
		return len(jobs) - 1
	}

	if linting {
		rubocop := add("rubocop", 4, math.Round(44*p), "success")
		brakeman := add("brakeman", 4, math.Round(37*p), "success")
		jobs[rubocop].steps = buildSteps(jobs[rubocop],
			[]stepSpec{{"Set up job", 2}, {"Check out the code", 2}, {"Set up Ruby", 3}},
			"Run RuboCop", nil, []string{"Post Check out the code", "Complete job"})
		jobs[brakeman].steps = buildSteps(jobs[brakeman],
			[]stepSpec{{"Set up job", 2}, {"Check out the code", 2}, {"Set up Ruby", 3}},
			"Scan for security problems", nil, []string{"Post Check out the code", "Complete job"})
		return jobs
	}

	changes := add("changes", 4, 9, "success")
	testDur := math.Round(268 * p)
	testOut := "success"
	if failed {
		testDur = 152
		testOut = "failure"
	}
	testIdx := add("test", 16, testDur, testOut)
	mult := 1.0
	if b.number == 13 {
		mult = 1.34
	}
	imageIdx := add("build", 16, math.Round(186*p*mult), "success")
	cucumberIdx := add("cucumber", 20, math.Round(301*p), "success")

	jobs[changes].steps = buildSteps(jobs[changes],
		[]stepSpec{{"Set up job", 1}, {"Check out the code", 4}},
		"Look for changes to the Rails app", nil, []string{"Post Check out the code", "Complete job"})
	jobs[testIdx].steps = buildSteps(jobs[testIdx],
		[]stepSpec{
			{"Set up job", 2}, {"Initialize containers", 4}, {"Check out the code", 3},
			{"Set up Ruby", 2}, {"Install gems", 6}, {"Build the stylesheet", 5},
			{"Set up databases", 6},
		},
		"RSpec tests", []string{"Save the spec runtimes"},
		[]string{"Post Check out the code", "Stop containers", "Complete job"})
	jobs[imageIdx].steps = buildSteps(jobs[imageIdx],
		[]stepSpec{{"Set up job", 2}, {"Check out the code", 3}, {"Set up Ruby", 2}, {"Install gems", 8}},
		"Build and push image", nil, []string{"Post Check out the code", "Complete job"})
	jobs[cucumberIdx].steps = buildSteps(jobs[cucumberIdx],
		[]stepSpec{
			{"Set up job", 2}, {"Initialize containers", 4}, {"Check out the code", 3},
			{"Set up Ruby", 2}, {"Install gems", 6}, {"Build the stylesheet", 5},
			{"Set up the database", 4},
		},
		"Cucumber features", nil, []string{"Post Check out the code", "Stop containers", "Complete job"})

	ready := 0.0
	for _, j := range jobs {
		ready = max(ready, j.end)
	}
	if b.branch == "main" && !cancelled {
		out := "success"
		if failed {
			out = "skipped"
		}
		deploy := add("deploy", ready+5, math.Round(76*p), out)
		jobs[deploy].created = ready + 1
		if failed {
			jobs[deploy].start = ready + 1
			jobs[deploy].end = ready + 1
		} else {
			jobs[deploy].steps = buildSteps(jobs[deploy],
				[]stepSpec{{"Set up job", 2}, {"Check out the code", 3}, {"Set up Ruby", 2}},
				"Deploy with Kamal", nil, []string{"Post Check out the code", "Complete job"})
		}
	} else if !cancelled {
		deploy := add("deploy", ready+1, 0, "skipped")
		jobs[deploy].created = ready + 1
	}
	return jobs
}

func demoEndOf(jobs []demoJob) float64 {
	end := 0.0
	for _, j := range jobs {
		end = max(end, j.end)
	}
	return end + 2
}

func demoISO(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func demoISOMs(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func (d *DemoClient) rerunFor(runID int64) (demoRerun, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rr, ok := d.reruns[runID]
	return rr, ok
}

func (d *DemoClient) runMap(b demoBuild, linting bool, now time.Time) map[string]any {
	id := int64(9000 + b.number*2)
	workflow := "Tests & Deploy"
	if linting {
		id++
		workflow = "Linting & Security"
	}
	started := d.startOf(b)
	if linting {
		started = started.Add(time.Second)
	}
	elapsed := d.elapsedOf(b, now)
	attempt := 1
	if rr, ok := d.rerunFor(id); ok {
		b.outcome = "running"
		started = rr.startedAt
		elapsed = max(0.0, now.Sub(rr.startedAt).Seconds())
		attempt = 2
	}

	jobs := demoPlan(b, linting)
	end := demoEndOf(jobs)
	done := elapsed >= end
	var anyFailed, anyCancelled bool
	for _, j := range jobs {
		if j.outcome == "failure" {
			anyFailed = true
		}
		if j.outcome == "cancelled" {
			anyCancelled = true
		}
	}
	status := "in_progress"
	var conclusion any
	updated := now
	if done {
		status = "completed"
		switch {
		case anyFailed:
			conclusion = "failure"
		case anyCancelled:
			conclusion = "cancelled"
		default:
			conclusion = "success"
		}
		updated = started.Add(time.Duration(end * float64(time.Second)))
	}
	return map[string]any{
		"id":             id,
		"name":           workflow,
		"display_title":  b.title,
		"head_branch":    b.branch,
		"event":          b.event,
		"actor":          map[string]any{"login": b.actor},
		"run_number":     int(id - 4000),
		"run_attempt":    attempt,
		"head_sha":       b.sha + "0e7d91c5a3b8f6240d17c9e2ab45f3068",
		"html_url":       fmt.Sprintf("%s/actions/runs/%d", demoWebURL, id),
		"status":         status,
		"conclusion":     conclusion,
		"run_started_at": demoISO(started),
		"updated_at":     demoISO(updated),
	}
}

func (d *DemoClient) runsJSON(sha string, now time.Time) []byte {
	var list []map[string]any
	for _, b := range demoBuilds {
		if sha != "" && !strings.HasPrefix(sha, b.sha) {
			continue
		}
		list = append(list, d.runMap(b, false, now), d.runMap(b, true, now))
		if b.number == 3 && sha == "" {
			list = append(list, map[string]any{
				"id":             8999,
				"name":           "Nightly evaluations",
				"display_title":  "Nightly evaluations",
				"head_branch":    "main",
				"event":          "schedule",
				"actor":          map[string]any{"login": "mira"},
				"run_number":     212,
				"run_attempt":    1,
				"head_sha":       b.sha + "0e7d91c5a3b8f6240d17c9e2ab45f3068",
				"html_url":       demoWebURL + "/actions/runs/8999",
				"status":         "completed",
				"conclusion":     "success",
				"run_started_at": demoISO(d.origin.Add(-500 * 60 * time.Second)),
				"updated_at":     demoISO(d.origin.Add(-479 * 60 * time.Second)),
			})
		}
	}
	raw, _ := json.Marshal(map[string]any{"workflow_runs": list})
	return raw
}

func (d *DemoClient) jobsJSON(runID int64, now time.Time) []byte {
	list := make([]map[string]any, 0)
	if runID == 8999 {
		started := d.origin.Add(-500 * 60 * time.Second)
		list = append(list, map[string]any{
			"id":            89990,
			"run_id":        runID,
			"name":          "evaluate",
			"workflow_name": "Nightly evaluations",
			"status":        "completed",
			"conclusion":    "success",
			"html_url":      fmt.Sprintf("%s/actions/runs/8999/job/89990", demoWebURL),
			"started_at":    demoISO(started),
			"completed_at":  demoISO(started.Add(21 * 60 * time.Second)),
			"steps":         []any{},
		})
	}
	if b, ok := demoBuildOfRun(runID); ok {
		linting := runID%2 == 1
		origJobs := demoPlan(b, linting)
		origOutcomes := make(map[int64]string, len(origJobs))
		for _, oj := range origJobs {
			origOutcomes[oj.id] = oj.outcome
		}
		elapsed := d.elapsedOf(b, now)
		base := d.startOf(b)
		rr, hasRerun := d.rerunFor(runID)
		if hasRerun {
			b.outcome = "running"
			base = rr.startedAt
			elapsed = max(0.0, now.Sub(rr.startedAt).Seconds())
		}
		at := func(sec float64) string {
			return demoISO(base.Add(time.Duration(sec * float64(time.Second))))
		}
		workflow := "Tests & Deploy"
		if linting {
			workflow = "Linting & Security"
		}
		for _, j := range demoPlan(b, linting) {
			jElapsed := elapsed
			if hasRerun && rr.failedOnly {
				if origOutcomes[j.id] == "success" {
					jElapsed = 1e9
				} else {
					j.created = 0
				}
			}
			if jElapsed < j.created {
				continue
			}
			skipped := j.outcome == "skipped"
			done := skipped || jElapsed >= j.end
			running := !done && jElapsed >= j.start
			steps := make([]map[string]any, 0, len(j.steps))
			if running || done {
				for i, s := range j.steps {
					stepDone := jElapsed >= s.end || s.outcome == "skipped"
					stepRunning := !stepDone && jElapsed >= s.start
					status := "queued"
					var conclusion, startedAt, completedAt any
					if stepDone {
						status = "completed"
						conclusion = s.outcome
						startedAt = at(s.start)
						completedAt = at(s.end)
					} else if stepRunning {
						status = "in_progress"
						startedAt = at(s.start)
					}
					steps = append(steps, map[string]any{
						"number":       i + 1,
						"name":         s.name,
						"status":       status,
						"conclusion":   conclusion,
						"started_at":   startedAt,
						"completed_at": completedAt,
					})
				}
			}
			status := "queued"
			var conclusion, completedAt any
			if done {
				status = "completed"
				conclusion = j.outcome
				completedAt = at(j.end)
			} else if running {
				status = "in_progress"
			}
			list = append(list, map[string]any{
				"id":            j.id,
				"run_id":        runID,
				"name":          j.name,
				"workflow_name": workflow,
				"status":        status,
				"conclusion":    conclusion,
				"html_url":      fmt.Sprintf("%s/actions/runs/%d/job/%d", demoWebURL, runID, j.id),
				"started_at":    at(j.start),
				"completed_at":  completedAt,
				"steps":         steps,
			})
		}
	}
	raw, _ := json.Marshal(map[string]any{"jobs": list})
	return raw
}

var demoExamples = []string{
	"Cart adds a gift card", "Cart removes an expired gift card", "Cart keeps its contents after signing in",
	"Checkout pays with a gift card", "Checkout splits a payment over a card and a gift card",
	"GiftCard rejects a code that was used", "GiftCard never lets the balance go negative",
	"Order ships to the billing address by default", "Order sends a receipt", "Order totals include shipping",
	"ShippingCost rounds to whole cents", "ShippingCost is free above fifty euros",
	"Products lists what is in stock", "Products shows one product", "Orders creates an order",
	"Orders cancels an order", "Search finds a product by its name", "Search ignores accents",
}

func demoChatter(step string) []string {
	switch {
	case step == "Set up job":
		return []string{
			"Current runner version: '2.338.2'", "Runner name: 'runner-3'",
			"##[group]GITHUB_TOKEN Permissions", "Contents: read", "Metadata: read", "##[endgroup]",
			"Prepare workflow directory", "Prepare all required actions", "Complete job name: test",
		}
	case step == "Initialize containers":
		return []string{
			"##[group]Checking docker version",
			"##[command]/usr/bin/docker version --format '{{.Server.APIVersion}}'", "'1.52'", "##[endgroup]",
			"##[group]Starting postgres service container", "##[command]/usr/bin/docker pull postgres:17",
			"Status: Image is up to date for postgres:17", "##[endgroup]", "postgres service is healthy.",
		}
	case step == "Check out the code":
		return []string{
			"##[group]Run actions/checkout@v6", "with:", "  repository: acme/storefront", "##[endgroup]",
			"Syncing repository: acme/storefront",
			"[command]/usr/bin/git fetch --depth=1 origin",
			"[command]/usr/bin/git checkout --progress --force main",
			"Switched to a new branch 'main'",
		}
	case step == "Set up Ruby":
		return []string{
			"##[group]Run ruby/setup-ruby@v1", "with:", "  ruby-version: .ruby-version", "##[endgroup]",
			"Using ruby 4.0.1 from the tool cache",
		}
	case step == "Install gems":
		return []string{
			"##[group]Run bundle install", "bundle install", "shell: /usr/bin/bash -e {0}", "##[endgroup]",
			"Fetching gem metadata from https://rubygems.org/.........",
			"Bundle complete! 87 Gemfile dependencies, 214 gems now installed.",
		}
	case step == "Build the stylesheet":
		return []string{"##[group]Run bin/rails tailwindcss:build", "bin/rails tailwindcss:build", "##[endgroup]", "Done in 3.2s"}
	case strings.HasPrefix(step, "Set up database") || step == "Set up the database":
		return []string{"##[group]Run bin/rails db:create db:schema:load", "bin/rails db:create db:schema:load", "##[endgroup]", "Created database 'storefront_test'"}
	case strings.HasPrefix(step, "Post "):
		return []string{"Post job cleanup.", "[command]/usr/bin/git version", "git version 2.43.0"}
	case step == "Stop containers":
		return []string{
			"Print service container logs: postgres",
			"##[command]/usr/bin/docker logs --details 7a20fec39d17",
			` 2026-01-01 10:00:01.104 UTC [329] ERROR:  duplicate key value violates unique constraint "index_gift_cards_on_code"`,
			` 2026-01-01 10:00:01.104 UTC [329] DETAIL:  Key (code)=(SPRING) already exists.`,
			"Stop and remove container: postgres",
		}
	case step == "Complete job":
		return []string{"Cleaning up orphan processes"}
	case step == "Save the spec runtimes":
		return []string{"##[group]Run actions/cache/save@v5", "##[endgroup]", "Cache saved with key: rspec-runtime-9028"}
	default:
		return []string{"##[group]Run " + strings.ToLower(step), "##[endgroup]"}
	}
}

func demoFailureText() []string {
	return []string{
		"",
		"Failures:",
		"",
		"  1) OrderTotal includes tax in the total",
		"     Failure/Error: expect(order.total).to eq(121.0)",
		"",
		"       expected: 121.0",
		"            got: 100.0",
		"",
		"       (compared using ==)",
		"     # ./spec/models/order_total_spec.rb:21:in 'block (2 levels) in <main>'",
		"     # ./spec/rails_helper.rb:48:in 'block (3 levels) in <top (required)>'",
		"",
		"  2) Checkout shows the tax on the summary",
		`     Failure/Error: expect(page).to have_text("VAT 21%")`,
		`       expected to find text "VAT 21%" in "Order summary Subtotal € 100,00 Total € 100,00"`,
		"     # ./spec/system/checkout_spec.rb:48:in 'block (2 levels) in <main>'",
		"     # ./spec/rails_helper.rb:48:in 'block (3 levels) in <top (required)>'",
		"",
		"Finished in 2 minutes 6.4 seconds (files took 3.79 seconds to load)",
		"78 examples, 2 failures",
		"",
		"Failed examples:",
		"",
		"rspec ./spec/models/order_total_spec.rb:18 # OrderTotal includes tax in the total",
		"rspec ./spec/system/checkout_spec.rb:44 # Checkout shows the tax on the summary",
		"",
		"Randomized with seed 24506",
		"",
	}
}

func demoWork(job demoJob, step demoStep) []string {
	if step.name == "RSpec tests" {
		lines := []string{
			"##[group]Run bundle exec parallel_rspec", "bundle exec parallel_rspec",
			"shell: /usr/bin/bash -e {0}", "env:", "  RAILS_ENV: test", "##[endgroup]",
			"Using recorded test runtime", "4 processes for 96 specs, ~ 24 specs per process",
		}
		shown := int((step.end - step.start) / 1.5)
		for i := range shown {
			sec := 0.08 + float64((i*37)%50)/100.0
			lines = append(lines, fmt.Sprintf("%s (%.2fs)", demoExamples[i%len(demoExamples)], sec))
		}
		if job.outcome == "failure" {
			lines = append(lines, demoFailureText()...)
			for proc := 2; proc <= 4; proc++ {
				lines = append(lines,
					"RSpec is shutting down and will print the summary report... Interrupt again to force quit.",
					"",
					fmt.Sprintf("Finished in 2 minutes %d seconds (files took 3.8 seconds to load)", 5+proc),
					fmt.Sprintf("%d examples, 0 failures", 70+proc*4),
					"",
					fmt.Sprintf("Randomized with seed %d", 48322+proc*911),
					"",
				)
			}
			lines = append(lines, "Tests Failed", "", "312 examples, 2 failures", "", "Took 133 seconds",
				"##[error]Process completed with exit code 1.")
		} else {
			lines = append(lines, "", "312 examples, 0 failures", "", fmt.Sprintf("Took %d seconds", int(step.end-step.start)))
		}
		return lines
	}
	lines := []string{"##[group]Run " + strings.ToLower(step.name), "##[endgroup]"}
	shown := int((step.end - step.start) / 3)
	for i := range shown {
		lines = append(lines, fmt.Sprintf("%s: part %d done", step.name, i+1))
	}
	return lines
}

func (d *DemoClient) written(b demoBuild, job demoJob, step demoStep) []byte {
	base := d.startOf(b)
	isWork := step.end-step.start > 12 || step.outcome == "failure"
	var lines []string
	if isWork {
		lines = demoWork(job, step)
	} else {
		lines = demoChatter(step.name)
	}
	until := max(step.start+0.4, step.end-0.05)
	gap := 0.0
	if len(lines) > 1 {
		gap = (until - step.start - 0.15) / float64(len(lines)-1)
	}
	var sb strings.Builder
	for i, line := range lines {
		offsetSec := step.start + 0.15 + max(0.0, gap)*float64(i)
		when := base.Add(time.Duration(offsetSec * float64(time.Second)))
		sb.WriteString(demoISOMs(when))
		sb.WriteByte(' ')
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

func demoJobOf(b demoBuild, jobID int64) (demoJob, bool) {
	for _, j := range demoPlan(b, (jobID/10)%2 == 1) {
		if j.id == jobID {
			return j, true
		}
	}
	return demoJob{}, false
}

func (d *DemoClient) jobLog(jobID int64, now time.Time) ([]byte, bool) {
	b, ok := demoBuildOfRun(jobID / 10)
	if !ok {
		return []byte("2026-01-01T10:00:00.0000000Z Nothing to see in this job.\n"), true
	}
	j, ok := demoJobOf(b, jobID)
	if !ok || d.elapsedOf(b, now) < j.end {
		return nil, false
	}
	var out []byte
	for _, s := range j.steps {
		if s.outcome != "skipped" {
			out = append(out, d.written(b, j, s)...)
		}
	}
	return out, true
}

func (d *DemoClient) stepLog(jobID int64, number int, now time.Time) ([]byte, bool) {
	b, ok := demoBuildOfRun(jobID / 10)
	if !ok {
		return nil, false
	}
	j, ok := demoJobOf(b, jobID)
	if !ok || number < 1 || number > len(j.steps) {
		return nil, false
	}
	s := j.steps[number-1]
	if s.outcome == "skipped" || d.elapsedOf(b, now) < s.end {
		return nil, false
	}
	return d.written(b, j, s), true
}

func (d *DemoClient) repositoriesJSON() []byte {
	type repoSpec struct {
		name, desc       string
		isPriv, archived bool
		pushedAgo        int
	}
	list := []repoSpec{
		{"acme/storefront", "The shop", true, false, 192},
		{"acme/storefront-api", "Orders, stock and payments for the shop", true, false, 41 * 60},
		{"mira/dotfiles", "", false, false, 3 * 3600},
		{"acme/design-system", "Buttons, forms and the type scale", true, false, 5 * 3600},
		{"acme/warehouse", "Picking lists and shipping labels", true, false, 26 * 3600},
		{"acme/infrastructure", "Servers, DNS and the deploy pipeline", true, false, 2 * 86400},
		{"acme/mobile", "The shop as an app", true, false, 4 * 86400},
		{"mira/blog", "", false, false, 9 * 86400},
		{"acme/newsletter", "The weekly mail to customers", true, false, 23 * 86400},
		{"acme/handbook", "How we work", false, false, 40 * 86400},
		{"acme/checkout-v1", "The old checkout, before Turbo", true, true, 300 * 86400},
	}
	out := make([]map[string]any, 0, len(list))
	for _, r := range list {
		var desc any
		if r.desc != "" {
			desc = r.desc
		}
		out = append(out, map[string]any{
			"full_name":   r.name,
			"description": desc,
			"private":     r.isPriv,
			"archived":    r.archived,
			"pushed_at":   demoISO(d.origin.Add(-time.Duration(r.pushedAgo) * time.Second)),
		})
	}
	raw, _ := json.Marshal(out)
	return raw
}

func (d *DemoClient) pullRequestsJSON() []byte {
	d.mu.Lock()
	prs := append([]demoPRState(nil), d.prs...)
	d.mu.Unlock()

	out := make([]map[string]any, 0, len(prs))
	for _, p := range prs {
		var mergedAt, mergeCommit any
		if p.mergedAt != "" {
			mergedAt = p.mergedAt
		}
		if p.mergeSHA != "" {
			mergeCommit = p.mergeSHA
		}
		out = append(out, map[string]any{
			"number":           p.number,
			"title":            p.title,
			"state":            p.state,
			"draft":            p.draft,
			"html_url":         fmt.Sprintf("%s/pull/%d", demoWebURL, p.number),
			"user":             map[string]any{"login": p.author},
			"head":             map[string]any{"ref": p.headRef, "sha": p.headSHA},
			"base":             map[string]any{"ref": p.baseRef},
			"merged_at":        mergedAt,
			"merge_commit_sha": mergeCommit,
			"updated_at":       p.updatedAt,
		})
	}
	raw, _ := json.Marshal(out)
	return raw
}

func (d *DemoClient) prFilesJSON(num int) []byte {
	var files []map[string]any
	switch num {
	case 15:
		files = []map[string]any{
			{
				"filename": "app/javascript/controllers/apple_pay_controller.js",
				"status":   "added", "additions": 31, "deletions": 0, "changes": 31,
				"patch": "@@ -0,0 +1,14 @@\n+import { Controller } from \"@hotwired/stimulus\"\n+\n+export default class extends Controller {\n+  connect() {\n+    if (window.ApplePaySession?.canMakePayments()) {\n+      this.element.hidden = false\n+    }\n+  }\n+}",
			},
			{
				"filename": "app/views/checkouts/show.html.erb",
				"status":   "modified", "additions": 11, "deletions": 8, "changes": 19,
				"patch": "@@ -18,10 +18,13 @@\n   <div class=\"payment-methods\">\n-    <%= f.submit \"Pay now\", class: \"btn-primary\" %>\n+    <button data-controller=\"apple-pay\" hidden class=\"btn-apple-pay\">\n+      Pay with Apple Pay\n+    </button>\n+    <%= f.submit \"Pay with card\", class: \"btn-primary\" %>\n   </div>",
			},
		}
	case 13:
		files = []map[string]any{
			{
				"filename": "app/models/order_total.rb",
				"status":   "modified", "additions": 24, "deletions": 9, "changes": 33,
				"patch": "@@ -12,9 +12,14 @@ class OrderTotal\n   def total\n-    subtotal + shipping\n+    subtotal + shipping + vat_amount\n+  end\n+\n+  def vat_amount\n+    (subtotal * 0.21).round(2)\n   end\n end",
			},
			{
				"filename": "spec/models/order_total_spec.rb",
				"status":   "modified", "additions": 41, "deletions": 10, "changes": 51,
				"patch": "@@ -15,6 +15,10 @@ RSpec.describe OrderTotal do\n   it \"includes tax in the total\" do\n+    order = OrderTotal.new(subtotal: 100.0)\n+    expect(order.total).to eq(121.0)\n   end",
			},
		}
	default:
		files = []map[string]any{
			{
				"filename": "CHANGELOG.md",
				"status":   "modified", "additions": 4, "deletions": 2, "changes": 6,
				"patch": fmt.Sprintf("@@ -1,4 +1,6 @@\n+## PR #%d\n+- Updated storefront checkout behavior", num),
			},
		}
	}
	raw, _ := json.Marshal(files)
	return raw
}

func (d *DemoClient) prCommentsJSON(num int) []byte {
	d.mu.Lock()
	list := append([]PRComment(nil), d.comments[num]...)
	d.mu.Unlock()

	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		item := map[string]any{
			"id":         c.ID,
			"path":       c.Path,
			"side":       c.Side,
			"line":       c.Line,
			"body":       c.Body,
			"created_at": c.CreatedAt,
			"user":       map[string]any{"login": c.Author},
		}
		if c.StartLine > 0 {
			item["start_line"] = c.StartLine
			item["start_side"] = c.StartSide
		}
		out = append(out, item)
	}
	raw, _ := json.Marshal(out)
	return raw
}

// Respond resolves a GitHub REST API path against the simulated demo dataset at `now`.
func (d *DemoClient) Respond(path string, now time.Time) ([]byte, bool) {
	bare, query, _ := strings.Cut(path, "?")
	bare = strings.TrimLeft(bare, "/")
	parts := strings.Split(bare, "/")

	if bare == "user" {
		return []byte(`{"login":"mira"}`), true
	}
	if bare == "user/repos" {
		return d.repositoriesJSON(), true
	}
	if strings.HasSuffix(bare, "/pulls") {
		return d.pullRequestsJSON(), true
	}
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "files" {
		num, _ := strconv.Atoi(parts[4])
		return d.prFilesJSON(num), true
	}
	if len(parts) == 6 && parts[3] == "pulls" && parts[5] == "comments" {
		num, _ := strconv.Atoi(parts[4])
		return d.prCommentsJSON(num), true
	}
	if strings.HasSuffix(bare, "/logs") {
		stepsIdx := -1
		for i, p := range parts {
			if p == "steps" {
				stepsIdx = i
				break
			}
		}
		if stepsIdx > 0 && stepsIdx+1 < len(parts) {
			jobID, _ := strconv.ParseInt(parts[stepsIdx-1], 10, 64)
			stepNum, _ := strconv.Atoi(parts[stepsIdx+1])
			return d.stepLog(jobID, stepNum, now)
		}
		if len(parts) >= 2 {
			jobID, _ := strconv.ParseInt(parts[len(parts)-2], 10, 64)
			return d.jobLog(jobID, now)
		}
		return nil, false
	}
	if strings.HasSuffix(bare, "/jobs") && len(parts) >= 2 {
		runID, _ := strconv.ParseInt(parts[len(parts)-2], 10, 64)
		return d.jobsJSON(runID, now), true
	}
	if len(parts) == 3 && parts[0] == "repos" {
		return []byte(`{"default_branch":"main"}`), true
	}
	var sha string
	for _, pair := range strings.Split(query, "&") {
		if after, ok := strings.CutPrefix(pair, "head_sha="); ok {
			sha = after
		}
	}
	return d.runsJSON(sha, now), true
}
