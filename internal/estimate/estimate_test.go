package estimate

import (
	"testing"
	"time"

	"github.com/x3x5g63/gh-ship/internal/github"
)

func TestQuantileAndRounded(t *testing.T) {
	if got := Quantile([]float64{4, 1, 3, 2, 5}, 0.5); got != 3.0 {
		t.Fatalf("Quantile odd = %v, want 3.0", got)
	}
	if got := Quantile([]float64{1, 2, 3, 4}, 0.5); got != 2.5 {
		t.Fatalf("Quantile even = %v, want 2.5", got)
	}
	if got := Quantile(nil, 0.5); got != -1.0 {
		t.Fatalf("Quantile empty = %v, want -1", got)
	}
	cases := []struct {
		in   float64
		want int
	}{
		{38, 40},
		{233, 230},
		{410, 420},
		{1000, 1020},
	}
	for _, tc := range cases {
		if got := Rounded(tc.in); got != tc.want {
			t.Fatalf("Rounded(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestComputeForecastWithPendingDeploy(t *testing.T) {
	earlierBuild := func(testDur, buildDur, deployDur float64) Earlier {
		ready := max(10+testDur, 10+buildDur)
		return Earlier{
			"test":   {Key: "test", State: "success", Start: 10, End: 10 + testDur},
			"build":  {Key: "build", State: "success", Start: 10, End: 10 + buildDur},
			"deploy": {Key: "deploy", State: "success", Start: ready + 2, End: ready + 2 + deployDur},
		}
	}
	history := []Earlier{
		earlierBuild(100, 80, 40),
		earlierBuild(110, 90, 45),
		earlierBuild(120, 100, 50),
	}
	now := []Job{
		{Key: "test", State: "running", Start: 10, End: -1},
		{Key: "build", State: "success", Start: 10, End: 95},
	}

	fc := ComputeForecast(now, 60, Spread{}, history)
	if !fc.Known || fc.Basis != "jobs" || fc.Samples != 3 {
		t.Fatalf("unexpected forecast metadata: %+v", fc)
	}
	if len(fc.Jobs) != 3 || !fc.Jobs[2].Expected || fc.Jobs[2].Key != "deploy" {
		t.Fatalf("expected predicted deploy job, got: %+v", fc.Jobs)
	}
	if fc.Total <= 120 {
		t.Fatalf("expected total > 120s including deploy, got %v", fc.Total)
	}
}

func TestLikeBuildsAndSpread(t *testing.T) {
	base := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	mk := func(key, branch, event, state string, minsAgo, dur int) github.Build {
		return github.Build{
			Key:       key,
			IsBuild:   true,
			Branch:    branch,
			Event:     event,
			State:     state,
			Seconds:   dur,
			StartedAt: base.Add(-time.Duration(minsAgo) * time.Minute).Format(time.RFC3339),
		}
	}
	current := mk("cur", "feat", "pull_request", "running", 1, 0)
	builds := []github.Build{
		current,
		mk("b1", "main", "push", "success", 10, 200),
		mk("b2", "pr1", "pull_request", "success", 20, 120),
		mk("b3", "pr2", "pull_request", "success", 30, 130),
		mk("b4", "pr3", "pull_request", "success", 40, 140),
	}
	like := LikeBuilds(builds, current, 16)
	if len(like) != 3 {
		t.Fatalf("expected 3 pull_request builds, got %d", len(like))
	}
	sp := ComputeSpread(like)
	if !sp.Known() || sp.Typical != 130 {
		t.Fatalf("unexpected spread: %+v", sp)
	}
}
