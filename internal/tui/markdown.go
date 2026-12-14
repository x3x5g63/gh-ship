package tui

import (
	"hash/fnv"
	"regexp"
	"strings"
	"sync"

	"charm.land/glamour/v2"
	gansi "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	detailsTagRe  = regexp.MustCompile(`(?i)^\s*</?details\s*>\s*$`)
	summaryLineRe = regexp.MustCompile(`(?i)^\s*<summary>(.*?)</summary>\s*$`)
)

type mdCacheKey struct {
	width int
	hash  uint64
}

var (
	mdMu        sync.RWMutex
	mdCache     = make(map[mdCacheKey][]string)
	mdRenderers = make(map[int]*glamour.TermRenderer)
)

// RenderMarkdown renders GitHub-flavored Markdown into terminal lines bounded by width via glamour/v2.
func RenderMarkdown(md string, width int) []string {
	width = max(12, width)
	normalized := strings.ReplaceAll(strings.TrimSpace(md), "\r", "")
	if normalized == "" {
		return nil
	}
	pre := preprocessDetailsTags(normalized)

	h := fnv.New64a()
	_, _ = h.Write([]byte(pre))
	key := mdCacheKey{width: width, hash: h.Sum64()}

	mdMu.RLock()
	if cached, ok := mdCache[key]; ok {
		mdMu.RUnlock()
		return cached
	}
	mdMu.RUnlock()

	out := renderWithGlamour(pre, width)

	mdMu.Lock()
	if len(mdCache) > 512 {
		clear(mdCache)
	}
	mdCache[key] = out
	mdMu.Unlock()
	return out
}

func preprocessDetailsTags(md string) string {
	rawLines := strings.Split(md, "\n")
	out := make([]string, 0, len(rawLines))
	inDetails := false
	for _, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		if detailsTagRe.MatchString(trimmed) {
			wasDetails := inDetails
			inDetails = strings.HasPrefix(strings.ToLower(trimmed), "<details")
			if wasDetails && !inDetails {
				out = append(out, "")
			}
			continue
		}
		if m := summaryLineRe.FindStringSubmatch(trimmed); len(m) == 2 {
			out = append(out, "▸ **"+strings.TrimSpace(m[1])+"**")
			continue
		}
		if inDetails && trimmed != "" {
			out = append(out, "  "+raw)
			continue
		}
		out = append(out, raw)
	}
	return strings.Join(out, "\n")
}

func getMarkdownRenderer(width int) (*glamour.TermRenderer, error) {
	mdMu.RLock()
	r, ok := mdRenderers[width]
	mdMu.RUnlock()
	if ok {
		return r, nil
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(ghShipMarkdownStyle()),
		glamour.WithWordWrap(width),
		glamour.WithEmoji(),
		glamour.WithPreservedNewLines(),
	)
	if err != nil {
		return nil, err
	}
	mdMu.Lock()
	if len(mdRenderers) > 32 {
		clear(mdRenderers)
	}
	mdRenderers[width] = r
	mdMu.Unlock()
	return r, nil
}

func renderWithGlamour(body string, width int) []string {
	r, err := getMarkdownRenderer(width)
	var rendered string
	if err == nil {
		rendered, err = r.Render(body)
	}
	if err != nil {
		return wrapPlain(body, width)
	}

	rawLines := strings.Split(rendered, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		trimmed := trimRightSpaces(l)
		if lipgloss.Width(trimmed) > width {
			for _, seg := range strings.Split(ansi.Wrap(trimmed, width, ""), "\n") {
				lines = append(lines, trimRightSpaces(seg))
			}
			continue
		}
		lines = append(lines, trimmed)
	}
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[0])) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func trimRightSpaces(s string) string {
	return strings.TrimRight(s, " \t")
}

func ghShipMarkdownStyle() gansi.StyleConfig {
	s := styles.ASCIIStyleConfig

	s.Document.Margin = uintPtr(0)
	s.Document.BlockPrefix = ""
	s.Document.BlockSuffix = ""

	s.Heading.Color = strPtr("3") // ANSI Yellow / Accent
	s.Heading.Bold = boolPtr(true)
	for _, h := range []*gansi.StyleBlock{&s.H1, &s.H2, &s.H3, &s.H4, &s.H5, &s.H6} {
		h.Color = strPtr("3")
		h.Bold = boolPtr(true)
		h.BackgroundColor = nil
		h.Prefix = ""
	}

	s.Strong.BlockPrefix, s.Strong.BlockSuffix = "", ""
	s.Strong.Bold = boolPtr(true)
	s.Emph.BlockPrefix, s.Emph.BlockSuffix = "", ""
	s.Emph.Italic = boolPtr(true)
	s.Strikethrough.Color = strPtr("8")
	s.Strikethrough.CrossedOut = boolPtr(true)

	s.Item.BlockPrefix = "• "
	s.Enumeration.Color = strPtr("3")
	s.Task.Ticked = "☑ "
	s.Task.Unticked = "☐ "

	s.BlockQuote.Color = strPtr("8")
	s.BlockQuote.Italic = boolPtr(true)
	s.BlockQuote.Indent = uintPtr(1)
	s.BlockQuote.IndentToken = strPtr("▎ ")

	s.HorizontalRule.Color = strPtr("8")
	s.HorizontalRule.Format = "\n──────────\n"

	s.Link.Color = strPtr("6")
	s.Link.Underline = boolPtr(true)
	s.LinkText.Color = strPtr("6")
	s.LinkText.Underline = boolPtr(true)

	s.Code.Color = strPtr("6")
	s.Code.Prefix = ""
	s.Code.Suffix = ""
	s.CodeBlock.Color = strPtr("6")
	s.CodeBlock.Margin = uintPtr(0)

	s.Table.Color = nil
	return s
}

func boolPtr(v bool) *bool    { return &v }
func uintPtr(v uint) *uint    { return &v }
func strPtr(v string) *string { return &v }
