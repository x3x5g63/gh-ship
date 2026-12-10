package compare

import (
	"testing"
	"time"

	"github.com/x3x5g63/gh-ship/internal/estimate"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func TestPreviousNotableJobsAndNotes(t *testing.T) {
	base := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	cur := github.Build{
		Key: "cur", IsBuild: true, Branch: "pr", State: "failure",
		StartedAt: base.Format(time.RFC3339),
	}
	prevMain := github.Build{
		Key: "m2", IsBuild: true, Branch: "main", State: "success", Seconds: 200,
		StartedAt: base.Add(-10 * time.Minute).Format(time.RFC3339),
	}
	olderMain := github.Build{
		Key: "m1", IsBuild: true, Branch: "main", State: "success", Seconds: 190,
		StartedAt: base.Add(-20 * time.Minute).Format(time.RFC3339),
	}
	gotPrev, ok := Previous([]github.Build{cur, prevMain, olderMain}, cur, "main")
	if !ok || gotPrev.Key != "m2" {
		t.Fatalf("Previous = (%+v, %v), want m2", gotPrev, ok)
	}

	if Notable(104, 100) {
		t.Fatal("4s diff should not be notable")
	}
	if !Notable(130, 100) {
		t.Fatal("30s on 100s should be notable")
	}

	nowJobs := []estimate.Job{
		{Key: "CI/test", State: "failure", Start: 10, End: 100},
		{Key: "CI/build", State: "success", Start: 10, End: 160},
		{Key: "CI/lint", State: "success", Start: 5, End: 20},
	}
	thenJobs := []estimate.Job{
		{Key: "CI/test", State: "success", Start: 10, End: 110},
		{Key: "CI/build", State: "success", Start: 10, End: 100},
		{Key: "CI/lint", State: "success", Start: 5, End: 19},
		{Key: "CI/deploy", State: "success", Start: 120, End: 160},
	}
	rows := Jobs(nowJobs, thenJobs, true)
	notes := Notes(rows)
	if len(notes) < 3 || notes[0] != "test broke" || notes[1] != "build 1m slower" || notes[2] != "deploy didn't run" {
		t.Fatalf("unexpected notes: %v", notes)
	}
}
