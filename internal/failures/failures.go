package failures

import (
	"regexp"
	"strings"

	"github.com/x3x5g63/gh-ship/internal/github"
)

// Failure describes a single test or error failure extracted from a job log.
type Failure struct {
	Line     int
	First    int
	Last     int
	Title    string
	Location string
	Detail   string
}

var (
	numberedRe        = regexp.MustCompile(`^\s{1,6}(\d+)\) (.+)$`)
	rspecCommandRe    = regexp.MustCompile(`^rspec (?:\./)?(\S+?:\d+)(?:\s+#\s*(.*))?$`)
	cucumberCommandRe = regexp.MustCompile(`^cucumber (\S+?:\d+)(?:\s+#\s*(.*))?$`)
	minitestNameRe    = regexp.MustCompile(`^(\S+#\S+) \[([^\]]+:\d+)\]:?$`)
	pytestRe          = regexp.MustCompile(`^FAILED (\S+)(?: - (.*))?$`)
	jestRe            = regexp.MustCompile(`^\s*● (.+ › .+)$`)
	goTestRe          = regexp.MustCompile(`^\s*--- FAIL: (\S+)`)
	annotationRe      = regexp.MustCompile(`^(\S+?)#L(\d+)(?:C\d+)?: (.+)$`)
)

type rspecState struct {
	section int
	open    []int
}

// Find extracts test runner failures and annotations from log lines[from..to] (inclusive).
// Pass to < 0 to scan until the end of lines.
func Find(lines []github.LogLine, from, to int) []Failure {
	if len(lines) == 0 {
		return nil
	}
	if to < 0 || to >= len(lines) {
		to = len(lines) - 1
	}
	if from < 0 {
		from = 0
	}
	if from > to {
		return nil
	}

	var found []Failure
	var lastResort []Failure
	rspec := rspecState{section: -1}
	cucumberSection := -1
	current := -1

	closeCurrent := func(before int) {
		if current >= 0 && found[current].Last < 0 {
			found[current].Last = before
		}
		current = -1
	}

	for i := from; i <= to; i++ {
		line := lines[i]
		text := line.Text
		trimmed := strings.TrimSpace(text)

		if line.Kind == github.KindError {
			closeCurrent(i - 1)
			f := Failure{
				Line:  i,
				First: i,
				Last:  i,
				Title: text,
			}
			if m := annotationRe.FindStringSubmatch(text); len(m) == 4 {
				f.Location = m[1] + ":" + m[2]
				f.Title = m[3]
			}
			if strings.HasPrefix(text, "Process completed with exit code") {
				lastResort = append(lastResort, f)
			} else {
				found = append(found, f)
			}
			continue
		}

		if trimmed == "Failures:" {
			closeCurrent(i - 1)
			rspec = rspecState{section: i}
			cucumberSection = -1
			continue
		}

		if rspec.section >= 0 {
			if m := numberedRe.FindStringSubmatch(text); len(m) == 3 {
				closeCurrent(i - 1)
				first := i
				if len(rspec.open) == 0 {
					first = rspec.section
				}
				found = append(found, Failure{
					Line:  i,
					First: first,
					Last:  -1,
					Title: strings.TrimSpace(m[2]),
				})
				current = len(found) - 1
				rspec.open = append(rspec.open, current)
				continue
			}
			if current >= 0 && found[current].Detail == "" && strings.HasPrefix(trimmed, "Failure/Error:") {
				found[current].Detail = strings.TrimSpace(strings.TrimPrefix(trimmed, "Failure/Error:"))
				continue
			}
			if strings.HasPrefix(trimmed, "Finished in ") || trimmed == "Failed examples:" {
				end := i - 1
				for end > rspec.section && strings.TrimSpace(lines[end].Text) == "" {
					end--
				}
				closeCurrent(end)
				continue
			}
		}

		if m := rspecCommandRe.FindStringSubmatch(trimmed); len(m) == 3 {
			if len(rspec.open) > 0 {
				idx := rspec.open[0]
				rspec.open = rspec.open[1:]
				found[idx].Location = m[1]
				if len(rspec.open) == 0 || found[idx].Last < 0 {
					found[idx].Last = i
				}
			} else {
				title := m[2]
				if title == "" {
					title = m[1]
				}
				found = append(found, Failure{
					Line:     i,
					First:    i,
					Last:     i,
					Location: m[1],
					Title:    title,
				})
			}
			continue
		}

		if trimmed == "Failing Scenarios:" {
			closeCurrent(i - 1)
			cucumberSection = i
			rspec.section = -1
			continue
		}
		if cucumberSection >= 0 {
			if m := cucumberCommandRe.FindStringSubmatch(trimmed); len(m) == 3 {
				title := m[2]
				if title == "" {
					title = m[1]
				}
				f := Failure{
					Line:     i,
					First:    cucumberSection,
					Last:     i,
					Location: m[1],
					Title:    title,
				}
				for j := range found {
					if found[j].First == cucumberSection {
						found[j].Last = i
					}
				}
				found = append(found, f)
				continue
			}
			if trimmed != "" {
				cucumberSection = -1
			}
		}

		// Minitest: "Failure:" or "Error:" on its own line, test name and location on the next.
		if (trimmed == "Failure:" || trimmed == "Error:") && i < to {
			if m := minitestNameRe.FindStringSubmatch(strings.TrimSpace(lines[i+1].Text)); len(m) == 3 {
				end := i + 1
				for end < to && strings.TrimSpace(lines[end+1].Text) != "" {
					end++
				}
				detail := ""
				if i+2 <= end {
					detail = strings.TrimSpace(lines[i+2].Text)
				}
				found = append(found, Failure{
					Line:     i,
					First:    i,
					Last:     end,
					Title:    m[1],
					Location: m[2],
					Detail:   detail,
				})
				i = end
				continue
			}
		}

		if m := pytestRe.FindStringSubmatch(text); len(m) >= 2 {
			loc := m[1]
			if idx := strings.Index(loc, "::"); idx >= 0 {
				loc = loc[:idx]
			}
			detail := ""
			if len(m) >= 3 {
				detail = m[2]
			}
			found = append(found, Failure{
				Line:     i,
				First:    i,
				Last:     i,
				Title:    strings.TrimSpace(m[1]),
				Location: loc,
				Detail:   detail,
			})
			continue
		}
		if m := jestRe.FindStringSubmatch(text); len(m) == 2 {
			found = append(found, Failure{
				Line:  i,
				First: i,
				Last:  i,
				Title: strings.TrimSpace(m[1]),
			})
			continue
		}
		if m := goTestRe.FindStringSubmatch(text); len(m) == 2 {
			found = append(found, Failure{
				Line:  i,
				First: i,
				Last:  i,
				Title: strings.TrimSpace(m[1]),
			})
			continue
		}
	}
	closeCurrent(to)

	for i := range found {
		if found[i].Last < found[i].Line {
			found[i].Last = found[i].Line
		}
	}
	if len(found) == 0 {
		return lastResort
	}
	return found
}

// Excerpt builds a deduplicated snippet of the failing blocks up to maxLines.
func Excerpt(lines []github.LogLine, found []Failure, maxLines int) string {
	if maxLines <= 0 {
		maxLines = 200
	}
	var out []string
	covered := -1
	for _, f := range found {
		first := max(covered+1, f.First)
		last := min(f.Last, len(lines)-1)
		if first > last {
			continue
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		for i := first; i <= last; i++ {
			if len(out) >= maxLines {
				out = append(out, "…")
				return strings.Join(out, "\n")
			}
			out = append(out, lines[i].Text)
		}
		covered = last
	}
	return strings.Join(out, "\n")
}
