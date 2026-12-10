package estimate

import (
	"cmp"
	"math"
	"slices"

	"github.com/x3x5g63/gh-ship/internal/github"
)

// Job represents one job with offsets in seconds since its build started (-1 if unknown).
type Job struct {
	Key   string
	State string // running, queued, success, failure, cancelled, skipped, pending
	Start float64
	End   float64
}

// Earlier holds the jobs that ran in a single historical build, keyed by job key.
type Earlier map[string]Job

// Spread holds the lower quartile, median, and upper quartile durations of passing builds.
type Spread struct {
	Samples int
	Low     float64
	Typical float64
	High    float64
}

// Known reports whether enough samples exist for a reliable build-level spread.
func (s Spread) Known() bool {
	return s.Samples >= 3
}

// JobForecast holds the simulated timing for one job in an active build.
type JobForecast struct {
	Key      string
	Expected bool
	Start    float64
	End      float64
	Low      float64
	High     float64
	Typical  float64
	Late     bool
}

// Forecast holds the estimated completion window and per-job predictions for a build.
type Forecast struct {
	Known   bool
	Basis   string // "jobs" or "builds"
	Samples int
	Elapsed float64
	Total   float64
	Low     float64
	High    float64
	Late    bool
	Over    float64
	Jobs    []JobForecast
}

// Quantile computes the q-th linear-interpolated quantile of values, or -1 if empty.
func Quantile(values []float64, q float64) float64 {
	if len(values) == 0 {
		return -1
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	at := q * float64(len(sorted)-1)
	below := int(math.Floor(at))
	above := min(below+1, len(sorted)-1)
	return sorted[below] + (sorted[above]-sorted[below])*(at-float64(below))
}

// LikeBuilds picks up to `most` finished builds older than `build` for comparison:
// same branch if >=3 passed, else same event if >=3 passed, else all finished builds.
func LikeBuilds(builds []github.Build, build github.Build, most int) []github.Build {
	started := github.Ms(build.StartedAt)
	var sameBranch, sameEvent, all []github.Build
	var passedOnBranch, passedOnEvent int

	for _, other := range builds {
		if other.Key == build.Key || !other.IsBuild || github.IsActive(other.State) ||
			other.State == "skipped" || github.Ms(other.StartedAt) > started {
			continue
		}
		passed := other.State == "success"
		all = append(all, other)
		if other.Event == build.Event {
			sameEvent = append(sameEvent, other)
			if passed {
				passedOnEvent++
			}
		}
		if other.Branch == build.Branch {
			sameBranch = append(sameBranch, other)
			if passed {
				passedOnBranch++
			}
		}
	}

	var chosen []github.Build
	switch {
	case passedOnBranch >= 3:
		chosen = sameBranch
	case passedOnEvent >= 3:
		chosen = sameEvent
	default:
		chosen = all
	}
	if most > 0 && len(chosen) > most {
		return chosen[:most]
	}
	return chosen
}

// ComputeSpread returns the duration quartiles for passing builds in `like`.
func ComputeSpread(like []github.Build) Spread {
	var seconds []float64
	for _, b := range like {
		if b.State == "success" {
			seconds = append(seconds, float64(b.Seconds))
		}
	}
	out := Spread{Samples: len(seconds)}
	if len(seconds) > 0 {
		out.Low = Quantile(seconds, 0.25)
		out.Typical = Quantile(seconds, 0.5)
		out.High = Quantile(seconds, 0.75)
	}
	return out
}

func jobRan(job Job) bool {
	return job.Start >= 0 && job.End >= job.Start && job.State != "skipped"
}

type habit struct {
	lengths []float64
	offsets []float64
	after   map[string]struct{}
	seen    int
}

// ComputeForecast plays the build forward across lower, median, and upper quartiles.
func ComputeForecast(jobs []Job, elapsed float64, builds Spread, earlier []Earlier) Forecast {
	out := Forecast{Elapsed: elapsed}

	// Only earlier builds that ran the jobs active/finished in this build apply.
	var alike []Earlier
	for _, build := range earlier {
		fits := true
		for _, job := range jobs {
			if job.State == "running" || job.State == "success" || job.State == "failure" {
				prev, ok := build[job.Key]
				if !ok || !jobRan(prev) {
					fits = false
					break
				}
			}
		}
		if fits {
			alike = append(alike, build)
		}
	}

	habits := make(map[string]*habit)
	for _, build := range alike {
		for key, j := range build {
			if !jobRan(j) {
				continue
			}
			h, ok := habits[key]
			if !ok {
				h = &habit{after: make(map[string]struct{})}
				habits[key] = h
			}
			h.lengths = append(h.lengths, j.End-j.Start)
			h.offsets = append(h.offsets, j.Start)

			before := make(map[string]struct{})
			for otherKey, other := range build {
				if otherKey != key && jobRan(other) && other.End <= j.Start+2 {
					before[otherKey] = struct{}{}
				}
			}
			if h.seen == 0 {
				h.after = before
			} else {
				for dep := range h.after {
					if _, keep := before[dep]; !keep {
						delete(h.after, dep)
					}
				}
			}
			h.seen++
		}
	}

	all := slices.Clone(jobs)
	present := make(map[string]struct{}, len(jobs))
	states := make(map[string]string, len(jobs))
	for _, job := range jobs {
		present[job.Key] = struct{}{}
		states[job.Key] = job.State
	}

	var expectedKeys []string
	for key, h := range habits {
		if _, exists := present[key]; !exists && h.seen*2 > len(alike) {
			expectedKeys = append(expectedKeys, key)
		}
	}
	slices.SortFunc(expectedKeys, func(a, b string) int {
		x, y := Quantile(habits[a].offsets, 0.5), Quantile(habits[b].offsets, 0.5)
		if x == y {
			return cmp.Compare(a, b)
		}
		return cmp.Compare(x, y)
	})

	dropped := make(map[string]struct{})
	for _, key := range expectedKeys {
		blocked := false
		for needed := range habits[key].after {
			st := states[needed]
			_, wasDropped := dropped[needed]
			if st == "failure" || st == "cancelled" || st == "skipped" || wasDropped {
				blocked = true
				break
			}
		}
		if blocked {
			dropped[key] = struct{}{}
			continue
		}
		all = append(all, Job{Key: key, State: "pending", Start: -1, End: -1})
	}

	quantiles := [3]float64{0.25, 0.5, 0.75}
	ends := [3]map[string]float64{make(map[string]float64), make(map[string]float64), make(map[string]float64)}
	var unheld [3]float64
	complete := len(all) > 0

	order := slices.Clone(all)
	rank := func(j Job) float64 {
		if j.Start >= 0 && j.State != "queued" && j.State != "pending" {
			return j.Start
		}
		if h, ok := habits[j.Key]; ok {
			return Quantile(h.offsets, 0.5)
		}
		return 1e12
	}
	slices.SortStableFunc(order, func(a, b Job) int {
		return cmp.Compare(rank(a), rank(b))
	})

	forecasts := make(map[string]JobForecast, len(all))
	for _, job := range order {
		jf := JobForecast{
			Key:      job.Key,
			Expected: job.State == "pending",
			Start:    -1,
			End:      -1,
			Low:      -1,
			High:     -1,
			Typical:  -1,
		}
		h, hasHabit := habits[job.Key]
		if hasHabit {
			jf.Typical = Quantile(h.lengths, 0.5)
		}
		finished := !github.IsActive(job.State) && job.State != "pending"

		var result [3]float64
		for q := range 3 {
			switch {
			case finished:
				jf.Start = job.Start
				if job.State == "skipped" {
					result[q] = max(0.0, job.Start)
				} else {
					result[q] = job.End
				}
			case job.State == "running" && job.Start >= 0:
				jf.Start = job.Start
				if !hasHabit {
					complete = false
					result[q] = elapsed
				} else {
					usual := job.Start + Quantile(h.lengths, quantiles[q])
					unheld[q] = max(unheld[q], usual)
					result[q] = max(elapsed, usual)
				}
			default:
				if !hasHabit {
					complete = false
					result[q] = elapsed
					continue
				}
				start := elapsed
				waits := false
				for needed := range h.after {
					if endVal, ok := ends[q][needed]; ok {
						start = max(start, endVal)
						waits = true
					}
				}
				if !waits {
					start = max(start, Quantile(h.offsets, 0.5))
				}
				if q == 1 {
					jf.Start = start
				}
				result[q] = start + Quantile(h.lengths, quantiles[q])
			}
			ends[q][job.Key] = result[q]
			if job.State != "running" {
				unheld[q] = max(unheld[q], result[q])
			}
		}
		jf.Low = result[0]
		jf.End = result[1]
		jf.High = result[2]
		jf.Late = job.State == "running" && hasHabit && jf.Typical >= 0 && elapsed-job.Start > jf.Typical+1
		forecasts[job.Key] = jf
	}

	out.Jobs = make([]JobForecast, 0, len(all))
	for _, job := range all {
		out.Jobs = append(out.Jobs, forecasts[job.Key])
	}

	latest := func(q int) float64 {
		end := elapsed
		for _, v := range ends[q] {
			end = max(end, v)
		}
		return end
	}

	if complete && len(alike) >= 2 {
		out.Known = true
		out.Basis = "jobs"
		out.Samples = len(alike)
		out.Total = latest(1)
		out.Low = min(latest(0), out.Total)
		out.High = max(latest(2), out.Total)
		out.Late = elapsed > unheld[2]+1
		out.Over = max(0.0, elapsed-unheld[1])
	} else if builds.Known() {
		out.Known = true
		out.Basis = "builds"
		out.Samples = builds.Samples
		out.Total = max(elapsed, builds.Typical)
		out.Low = min(builds.Low, out.Total)
		out.High = max(builds.High, out.Total)
		out.Late = elapsed > builds.High+1
		out.Over = max(0.0, elapsed-builds.Typical)
	}
	return out
}

// Rounded snaps estimated remaining seconds to a trustworthy step size.
func Rounded(seconds float64) int {
	var step float64
	switch {
	case seconds < 60:
		step = 5
	case seconds < 300:
		step = 10
	case seconds < 900:
		step = 30
	default:
		step = 60
	}
	return int(math.Round(seconds/step) * step)
}
