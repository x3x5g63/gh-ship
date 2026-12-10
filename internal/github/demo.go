package github

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const demoWebURL = "https://github.com/acme/storefront"

// DemoClient serves an offline simulated GitHub API for acme/storefront.
type DemoClient struct {
	origin time.Time
}

// NewDemoClient creates a DemoClient anchored at the given start time (defaults to now).
func NewDemoClient(started time.Time) *DemoClient {
	if started.IsZero() {
		started = time.Now().UTC()
	}
	return &DemoClient{origin: started.UTC().Truncate(time.Second)}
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

func (d *DemoClient) runMap(b demoBuild, linting bool, now time.Time) map[string]any {
	jobs := demoPlan(b, linting)
	elapsed := d.elapsedOf(b, now)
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
	started := d.startOf(b)
	if linting {
		started = started.Add(time.Second)
	}
	id := int64(9000 + b.number*2)
	workflow := "Tests & Deploy"
	if linting {
		id++
		workflow = "Linting & Security"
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
		updated = d.startOf(b).Add(time.Duration(end * float64(time.Second)))
	}
	return map[string]any{
		"id":             id,
		"name":           workflow,
		"display_title":  b.title,
		"head_branch":    b.branch,
		"event":          b.event,
		"actor":          map[string]any{"login": b.actor},
		"run_number":     int(id - 4000),
		"run_attempt":    1,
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
		elapsed := d.elapsedOf(b, now)
		base := d.startOf(b)
		at := func(sec float64) string {
			return demoISO(base.Add(time.Duration(sec * float64(time.Second))))
		}
		workflow := "Tests & Deploy"
		if linting {
			workflow = "Linting & Security"
		}
		for _, j := range demoPlan(b, linting) {
			if elapsed < j.created {
				continue
			}
			skipped := j.outcome == "skipped"
			done := skipped || elapsed >= j.end
			running := !done && elapsed >= j.start
			steps := make([]map[string]any, 0, len(j.steps))
			if running || done {
				for i, s := range j.steps {
					stepDone := elapsed >= s.end || s.outcome == "skipped"
					stepRunning := !stepDone && elapsed >= s.start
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
	padSHA := func(short string) string {
		return short + "0e7d91c5a3b8f6240d17c9e2ab45f3068"
	}
	type prSpec struct {
		number   int
		title    string
		state    string
		draft    bool
		author   string
		headRef  string
		headSHA  string
		baseRef  string
		merged   bool
		mergeSHA string
		agoSec   int
	}
	list := []prSpec{
		{15, "Add mobile Apple Pay button", "open", false, "mira", "apple-pay", "9a2d5ef", "main", false, "", 75},
		{14, "Add gift cards to checkout", "closed", false, "mira", "gift-cards", "c07a3de", "main", true, "4f1c2ab", 192},
		{13, "Show order totals with tax", "open", false, "tomas", "order-totals", "b83e01d", "main", false, "", 26 * 60},
		{11, "Bump rails from 8.1.1 to 8.1.2", "closed", false, "dependabot", "dependabot/bundler/rails-8.1.2", "e2a94c7", "main", true, "0d7b3e9", 59 * 60},
		{10, "Experimental GraphQL storefront API", "closed", false, "tomas", "graphql-api", "dead001", "main", false, "", 160 * 60},
	}
	out := make([]map[string]any, 0, len(list))
	for _, p := range list {
		var mergedAt, mergeCommit any
		if p.merged {
			mergedAt = demoISO(d.origin.Add(-time.Duration(p.agoSec) * time.Second))
			mergeCommit = padSHA(p.mergeSHA)
		}
		out = append(out, map[string]any{
			"number":           p.number,
			"title":            p.title,
			"state":            p.state,
			"draft":            p.draft,
			"html_url":         fmt.Sprintf("%s/pull/%d", demoWebURL, p.number),
			"user":             map[string]any{"login": p.author},
			"head":             map[string]any{"ref": p.headRef, "sha": padSHA(p.headSHA)},
			"base":             map[string]any{"ref": p.baseRef},
			"merged_at":        mergedAt,
			"merge_commit_sha": mergeCommit,
			"updated_at":       demoISO(d.origin.Add(-time.Duration(p.agoSec) * time.Second)),
		})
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
