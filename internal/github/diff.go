package github

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var hunkHeaderRe = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// PatchLine represents one line of a unified diff patch with its LEFT/RIGHT file line numbers.
type PatchLine struct {
	Text    string
	Kind    string // hunk, add, del, context, meta
	OldLine int    // 1-based line on LEFT (base), 0 if not applicable
	NewLine int    // 1-based line on RIGHT (head), 0 if not applicable
}

// CommentTarget returns the GitHub API side ("LEFT" or "RIGHT") and line number for this patch line.
func (l PatchLine) CommentTarget() (side string, line int, ok bool) {
	switch l.Kind {
	case "del":
		if l.OldLine > 0 {
			return "LEFT", l.OldLine, true
		}
	case "add", "context":
		if l.NewLine > 0 {
			return "RIGHT", l.NewLine, true
		}
	}
	return "", 0, false
}

// ParsePatchLines parses a GitHub unified diff patch into numbered lines.
func ParsePatchLines(patch string) []PatchLine {
	if patch == "" {
		return nil
	}
	rawLines := strings.Split(strings.ReplaceAll(patch, "\r", ""), "\n")
	out := make([]PatchLine, 0, len(rawLines))
	oldCur, newCur := 0, 0
	inHunk := false

	for _, raw := range rawLines {
		if m := hunkHeaderRe.FindStringSubmatch(raw); len(m) == 3 {
			oldCur, _ = strconv.Atoi(m[1])
			newCur, _ = strconv.Atoi(m[2])
			inHunk = true
			out = append(out, PatchLine{Text: raw, Kind: "hunk"})
			continue
		}
		if !inHunk {
			out = append(out, PatchLine{Text: raw, Kind: "meta"})
			continue
		}
		switch {
		case strings.HasPrefix(raw, "+"):
			out = append(out, PatchLine{Text: raw, Kind: "add", NewLine: newCur})
			newCur++
		case strings.HasPrefix(raw, "-"):
			out = append(out, PatchLine{Text: raw, Kind: "del", OldLine: oldCur})
			oldCur++
		case strings.HasPrefix(raw, `\`):
			out = append(out, PatchLine{Text: raw, Kind: "meta"})
		default:
			out = append(out, PatchLine{Text: raw, Kind: "context", OldLine: oldCur, NewLine: newCur})
			oldCur++
			newCur++
		}
	}
	return out
}

// PRComment represents an existing or pending inline diff comment on a pull request.
type PRComment struct {
	ID              int64
	NodeID          string
	ThreadID        string
	PendingReviewID string
	State           string // "PENDING" or "SUBMITTED"
	Resolved        bool
	SubjectType     string // "LINE" or "FILE"
	Path            string
	Side            string // "RIGHT" or "LEFT"
	Line            int
	StartSide       string
	StartLine       int
	Author          string
	Body            string
	CreatedAt       string
	Draft           bool
	Reactions       []Reaction
	ViewerDidAuthor bool
	ViewerCanUpdate bool
	ViewerCanDelete bool
	ViewerCanReact  bool
}

// MergeCommentThreads enriches REST PR comments with GraphQL review thread IDs and resolution state.
func MergeCommentThreads(rest []PRComment, threads []PRComment) []PRComment {
	if len(threads) == 0 {
		return rest
	}
	byID := make(map[int64]PRComment, len(threads))
	for _, tc := range threads {
		if tc.ID > 0 {
			byID[tc.ID] = tc
		}
	}
	if len(rest) == 0 {
		return threads
	}
	out := make([]PRComment, 0, len(rest))
	seen := make(map[int64]bool, len(rest))
	for _, rc := range rest {
		if tc, ok := byID[rc.ID]; ok {
			rc.NodeID = tc.NodeID
			rc.ThreadID = tc.ThreadID
			rc.PendingReviewID = tc.PendingReviewID
			rc.State = tc.State
			rc.Resolved = tc.Resolved
			rc.SubjectType = tc.SubjectType
			rc.Draft = rc.Draft || tc.Draft || tc.State == "PENDING"
			rc.Reactions = tc.Reactions
			rc.ViewerDidAuthor = tc.ViewerDidAuthor
			rc.ViewerCanUpdate = tc.ViewerCanUpdate
			rc.ViewerCanDelete = tc.ViewerCanDelete
			rc.ViewerCanReact = tc.ViewerCanReact
			if rc.Line == 0 && tc.Line > 0 {
				rc.Line = tc.Line
			}
			if rc.StartLine == 0 && tc.StartLine > 0 {
				rc.StartLine = tc.StartLine
				rc.StartSide = tc.StartSide
			}
		}
		seen[rc.ID] = true
		out = append(out, rc)
	}
	for _, tc := range threads {
		if tc.ID > 0 && !seen[tc.ID] {
			out = append(out, tc)
		}
	}
	return out
}

// ParsePRComments decodes inline review comments from GET repos/{owner}/{repo}/pulls/{num}/comments.
func ParsePRComments(raw []byte) ([]PRComment, error) {
	var payload []struct {
		ID        int64  `json:"id"`
		Path      string `json:"path"`
		Side      string `json:"side"`
		Line      int    `json:"line"`
		OrigLine  int    `json:"original_line"`
		StartSide string `json:"start_side"`
		StartLine int    `json:"start_line"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("GitHub PR comments response isn't JSON: %w", err)
	}
	comments := make([]PRComment, 0, len(payload))
	for _, c := range payload {
		line := c.Line
		if line == 0 {
			line = c.OrigLine
		}
		side := c.Side
		if side == "" {
			side = "RIGHT"
		}
		comments = append(comments, PRComment{
			ID:        c.ID,
			Path:      c.Path,
			Side:      side,
			Line:      line,
			StartSide: c.StartSide,
			StartLine: c.StartLine,
			Author:    c.User.Login,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
		})
	}
	return comments, nil
}
