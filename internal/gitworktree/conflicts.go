package gitworktree

import (
	"fmt"
	"strings"
)

// Choice specifies which side of a conflict block to keep.
type Choice string

const (
	ChoiceOurs   Choice = "ours"
	ChoiceTheirs Choice = "theirs"
	ChoiceBoth   Choice = "both"
)

// ConflictBlock represents one git conflict marker region inside a file.
type ConflictBlock struct {
	Index       int
	OursLabel   string
	BaseLabel   string
	TheirsLabel string
	OursLines   []string
	BaseLines   []string
	TheirsLines []string
	StartLine   int // 1-based line number of <<<<<<< marker
	EndLine     int // 1-based line number of >>>>>>> marker
}

// ConflictFile tracks one unmerged/conflicted path inside an active worktree session.
type ConflictFile struct {
	Path       string
	StatusCode string // git status --porcelain code (e.g. UU, AA, DU, UD)
	Binary     bool
	Resolved   bool
	Blocks     []ConflictBlock
	Preview    string // Raw content snippet around first conflict or full file
}

// HasConflictMarkers reports whether content still contains standard git conflict markers.
func HasConflictMarkers(content string) bool {
	for _, line := range splitLinesKeepTrailing(content) {
		if strings.HasPrefix(line, "<<<<<<< ") || line == "<<<<<<<" ||
			line == "=======" ||
			strings.HasPrefix(line, ">>>>>>> ") || line == ">>>>>>>" {
			return true
		}
	}
	return false
}

// ParseConflicts extracts all <<<<<<< / ||||||| / ======= / >>>>>>> conflict blocks from content.
func ParseConflicts(content string) ([]ConflictBlock, error) {
	if content == "" {
		return nil, nil
	}
	lines, _ := splitFileLines(content)

	var blocks []ConflictBlock
	const (
		stateNone = iota
		stateOurs
		stateBase
		stateTheirs
	)
	state := stateNone
	var cur ConflictBlock

	for i, line := range lines {
		lineNo := i + 1
		switch state {
		case stateNone:
			if strings.HasPrefix(line, "<<<<<<<") {
				state = stateOurs
				cur = ConflictBlock{
					Index:     len(blocks),
					OursLabel: strings.TrimSpace(strings.TrimPrefix(line, "<<<<<<<")),
					StartLine: lineNo,
				}
			}
		case stateOurs:
			switch {
			case strings.HasPrefix(line, "|||||||"):
				state = stateBase
				cur.BaseLabel = strings.TrimSpace(strings.TrimPrefix(line, "|||||||"))
			case line == "=======":
				state = stateTheirs
			default:
				cur.OursLines = append(cur.OursLines, line)
			}
		case stateBase:
			if line == "=======" {
				state = stateTheirs
			} else {
				cur.BaseLines = append(cur.BaseLines, line)
			}
		case stateTheirs:
			if strings.HasPrefix(line, ">>>>>>>") {
				cur.TheirsLabel = strings.TrimSpace(strings.TrimPrefix(line, ">>>>>>>"))
				cur.EndLine = lineNo
				blocks = append(blocks, cur)
				state = stateNone
				cur = ConflictBlock{}
			} else {
				cur.TheirsLines = append(cur.TheirsLines, line)
			}
		}
	}
	if state != stateNone {
		return nil, fmt.Errorf("unterminated conflict block starting at line %d", cur.StartLine)
	}
	return blocks, nil
}

// ResolveConflictBlock replaces the block at blockIdx (or all blocks if blockIdx < 0) with choice.
func ResolveConflictBlock(content string, blockIdx int, choice Choice) (string, error) {
	blocks, err := ParseConflicts(content)
	if err != nil {
		return "", err
	}
	if len(blocks) == 0 {
		return "", fmt.Errorf("no conflict blocks found")
	}
	if blockIdx >= len(blocks) {
		return "", fmt.Errorf("conflict block %d out of range (%d blocks)", blockIdx, len(blocks))
	}

	lines, trailingNL := splitFileLines(content)
	var out []string
	cursor := 0 // 0-based index into lines
	for _, b := range blocks {
		startIdx := b.StartLine - 1
		endIdx := b.EndLine - 1
		out = append(out, lines[cursor:startIdx]...)
		if blockIdx < 0 || b.Index == blockIdx {
			chosen, err := pickBlockLines(b, choice)
			if err != nil {
				return "", err
			}
			out = append(out, chosen...)
		} else {
			out = append(out, lines[startIdx:endIdx+1]...)
		}
		cursor = endIdx + 1
	}
	out = append(out, lines[cursor:]...)

	res := strings.Join(out, "\n")
	if trailingNL && (len(out) > 0 || res != "") {
		res += "\n"
	}
	return res, nil
}

func pickBlockLines(b ConflictBlock, choice Choice) ([]string, error) {
	switch choice {
	case ChoiceOurs:
		return append([]string(nil), b.OursLines...), nil
	case ChoiceTheirs:
		return append([]string(nil), b.TheirsLines...), nil
	case ChoiceBoth:
		both := make([]string, 0, len(b.OursLines)+len(b.TheirsLines))
		both = append(both, b.OursLines...)
		both = append(both, b.TheirsLines...)
		return both, nil
	default:
		return nil, fmt.Errorf("unknown conflict choice %q", choice)
	}
}

func splitFileLines(content string) ([]string, bool) {
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	trailingNL := strings.HasSuffix(norm, "\n")
	if trailingNL {
		norm = strings.TrimSuffix(norm, "\n")
	}
	if norm == "" {
		return nil, trailingNL
	}
	return strings.Split(norm, "\n"), trailingNL
}

func splitLinesKeepTrailing(content string) []string {
	lines, _ := splitFileLines(content)
	return lines
}
