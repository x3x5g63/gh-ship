package compare

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/x3x5g63/gh-ship/internal/estimate"
	"github.com/x3x5g63/gh-ship/internal/github"
)

// Row captures the comparison between a job in the current build and the previous main build.
type Row struct {
	Key       string
	NowState  string
	ThenState string
	Now       float64
	Then      float64
	ThenStart float64
	ThenEnd   float64
	Delta     float64
	Verdict   string // broke, fixed, slower, faster, same, new, gone, or ""
}

// Previous returns the newest finished build on `branch` that started earlier than `build`.
func Previous(builds []github.Build, build github.Build, branch string) (github.Build, bool) {
	started := github.Ms(build.StartedAt)
	var found github.Build
	hasFound := false
	for _, other := range builds {
		if other.Key == build.Key || !other.IsBuild || other.Branch != branch ||
			github.IsActive(other.State) || other.State == "skipped" {
			continue
		}
		at := github.Ms(other.StartedAt)
		if at >= started {
			continue
		}
		if !hasFound || at > github.Ms(found.StartedAt) {
			found = other
			hasFound = true
		}
	}
	return found, hasFound
}

// Notable reports whether two durations differ by more than 5 seconds and more than 15%.
func Notable(now, then float64) bool {
	return math.Abs(now-then) > max(5.0, then*0.15)
}

func jobRan(job estimate.Job) bool {
	return job.Start >= 0 && job.End >= job.Start && job.State != "skipped" &&
		job.State != "queued" && job.State != "pending"
}

// Jobs compares the current build's jobs against an earlier build's jobs.
func Jobs(now, then []estimate.Job, finished bool) []Row {
	earlier := make(map[string]estimate.Job, len(then))
	for _, job := range then {
		earlier[job.Key] = job
	}

	rows := make([]Row, 0, len(now))
	for _, job := range now {
		row := Row{
			Key:       job.Key,
			NowState:  job.State,
			Now:       -1,
			Then:      -1,
			ThenStart: -1,
			ThenEnd:   -1,
		}
		if jobRan(job) {
			row.Now = job.End - job.Start
		}
		was, known := earlier[job.Key]
		if known {
			row.ThenState = was.State
			if jobRan(was) {
				row.Then = was.End - was.Start
				row.ThenStart = was.Start
				row.ThenEnd = was.End
			}
		}
		both := row.Now >= 0 && row.Then >= 0
		if both {
			row.Delta = row.Now - row.Then
		}

		switch {
		case job.State == "failure" && row.ThenState != "failure":
			row.Verdict = "broke"
		case job.State == "success" && row.ThenState == "failure":
			row.Verdict = "fixed"
		case !known && jobRan(job):
			row.Verdict = "new"
		case both && job.State == "running":
			if row.Delta > 0 && Notable(row.Now, row.Then) {
				row.Verdict = "slower"
			}
		case both && job.State == "success" && row.ThenState == "success":
			if !Notable(row.Now, row.Then) {
				row.Verdict = "same"
			} else if row.Delta > 0 {
				row.Verdict = "slower"
			} else {
				row.Verdict = "faster"
			}
		}
		rows = append(rows, row)
		delete(earlier, job.Key)
	}

	if finished {
		for _, was := range then {
			if _, remaining := earlier[was.Key]; !remaining || !jobRan(was) {
				continue
			}
			rows = append(rows, Row{
				Key:       was.Key,
				ThenState: was.State,
				Now:       -1,
				Then:      was.End - was.Start,
				ThenStart: was.Start,
				ThenEnd:   was.End,
				Verdict:   "gone",
			})
		}
	}
	return rows
}

func jobShortName(key string) string {
	if idx := strings.LastIndex(key, "/"); idx >= 0 {
		return key[idx+1:]
	}
	return key
}

func formatDelta(seconds float64) string {
	s := int(math.Round(math.Abs(seconds)))
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	if s%60 != 0 {
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dm", s/60)
}

// Notes summarizes notable differences worst-first ("test broke", "build 58s slower", ...).
func Notes(rows []Row) []string {
	var out []string
	for _, row := range rows {
		if row.Verdict == "broke" {
			out = append(out, jobShortName(row.Key)+" broke")
		}
	}
	var slower []Row
	for _, row := range rows {
		if row.Verdict == "slower" {
			slower = append(slower, row)
		}
	}
	slices.SortStableFunc(slower, func(a, b Row) int {
		return cmp.Compare(b.Delta, a.Delta)
	})
	for _, row := range slower {
		out = append(out, fmt.Sprintf("%s %s slower", jobShortName(row.Key), formatDelta(row.Delta)))
	}
	for _, row := range rows {
		if row.Verdict == "gone" {
			out = append(out, jobShortName(row.Key)+" didn't run")
		}
	}
	for _, row := range rows {
		if row.Verdict == "fixed" {
			out = append(out, jobShortName(row.Key)+" fixed")
		}
	}
	for _, row := range rows {
		if row.Verdict == "faster" {
			out = append(out, fmt.Sprintf("%s %s faster", jobShortName(row.Key), formatDelta(row.Delta)))
		}
	}
	return out
}
