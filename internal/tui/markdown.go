package tui

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	orderedListRe = regexp.MustCompile(`^(\s*)(\d+)\.\s+(.*)$`)
	tableSepRe    = regexp.MustCompile(`^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?$`)
	detailsTagRe  = regexp.MustCompile(`(?i)^\s*</?details\s*>\s*$`)
	summaryLineRe = regexp.MustCompile(`(?i)^\s*<summary>(.*?)</summary>\s*$`)
)

// RenderMarkdown renders GitHub-flavored Markdown into terminal lines bounded by width.
func RenderMarkdown(md string, width int) []string {
	width = max(12, width)
	normalized := strings.ReplaceAll(strings.TrimSpace(md), "\r", "")
	if normalized == "" {
		return nil
	}

	rawLines := strings.Split(normalized, "\n")
	var out []string
	inCode := false
	codeFence := ""
	inDetails := false

	for i := 0; i < len(rawLines); i++ {
		raw := rawLines[i]
		trimmed := strings.TrimSpace(raw)

		if !inCode && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			codeFence = trimmed[:3]
			lang := strings.TrimSpace(trimmed[3:])
			inCode = true
			if lang != "" {
				out = append(out, StyleDim.Render("  ┌─ "+lang))
			} else {
				out = append(out, StyleDim.Render("  ┌─"))
			}
			continue
		}
		if inCode {
			if strings.HasPrefix(trimmed, codeFence) {
				inCode = false
				codeFence = ""
				out = append(out, StyleDim.Render("  └─"))
				continue
			}
			codeW := max(8, width-4)
			for _, seg := range wrapPlain(raw, codeW) {
				out = append(out, StyleDim.Render("  │ ")+StyleInfo.Render(seg))
			}
			continue
		}

		if detailsTagRe.MatchString(raw) {
			inDetails = !strings.Contains(strings.ToLower(raw), "</details")
			continue
		}
		if m := summaryLineRe.FindStringSubmatch(raw); len(m) == 2 {
			sumText := strings.TrimSpace(m[1])
			out = append(out, wrapStyled("▸ "+sumText, width-2, StyleBold)...)
			continue
		}

		if trimmed == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}

		if isHorizontalRule(trimmed) {
			out = append(out, StyleDim.Render(strings.Repeat("─", max(4, width))))
			continue
		}

		// Table detection: header row followed by | --- | --- | separator.
		if i+1 < len(rawLines) && looksLikeTableRow(raw) && tableSepRe.MatchString(strings.TrimSpace(rawLines[i+1])) {
			var tableLines []string
			tableLines = append(tableLines, raw)
			j := i + 2
			for j < len(rawLines) && looksLikeTableRow(rawLines[j]) {
				tableLines = append(tableLines, rawLines[j])
				j++
			}
			out = append(out, renderMarkdownTable(tableLines, width)...)
			i = j - 1
			continue
		}

		// Headings: # .. ######
		if level, title, ok := parseHeading(trimmed); ok {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			hStyle := StyleBold
			if level <= 2 {
				hStyle = StyleAccentBd
			} else if level == 3 {
				hStyle = StyleInfo.Bold(true)
			}
			out = append(out, wrapStyled(stripInlineMarks(title), width, hStyle)...)
			continue
		}

		// Blockquote: > ...
		if strings.HasPrefix(trimmed, ">") {
			quoteBody := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			bar := StyleDim.Render("▎ ")
			for _, seg := range wrapStyled(renderInlineMarkdown(quoteBody), max(8, width-2), lipgloss.NewStyle()) {
				out = append(out, bar+seg)
			}
			continue
		}

		// Lists (unordered, task, ordered)
		if prefix, indent, itemText, ok := parseListItem(raw); ok {
			lead := strings.Repeat(" ", indent) + prefix + " "
			leadW := lipgloss.Width(lead)
			bodyW := max(8, width-leadW)
			segs := wrapStyled(renderInlineMarkdown(itemText), bodyW, lipgloss.NewStyle())
			for si, seg := range segs {
				if si == 0 {
					out = append(out, lead+seg)
				} else {
					out = append(out, strings.Repeat(" ", leadW)+seg)
				}
			}
			continue
		}

		indentPrefix := ""
		textW := width
		if inDetails {
			indentPrefix = "  "
			textW = max(8, width-2)
		}
		for _, seg := range wrapStyled(renderInlineMarkdown(trimmed), textW, lipgloss.NewStyle()) {
			out = append(out, indentPrefix+seg)
		}
	}

	if inCode {
		out = append(out, StyleDim.Render("  └─"))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func isHorizontalRule(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	ch := trimmed[0]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	count := 0
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == ch {
			count++
		} else if trimmed[i] != ' ' {
			return false
		}
	}
	return count >= 3
}

func parseHeading(trimmed string) (int, string, bool) {
	level := 0
	for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level >= len(trimmed) || trimmed[level] != ' ' {
		return 0, "", false
	}
	title := strings.TrimSpace(trimmed[level+1:])
	title = strings.TrimRight(title, "# ")
	if title == "" {
		return 0, "", false
	}
	return level, title, true
}

func parseListItem(raw string) (bullet string, indent int, body string, ok bool) {
	spaces := 0
	for spaces < len(raw) && raw[spaces] == ' ' {
		spaces++
	}
	rest := raw[spaces:]
	indent = min(6, (spaces/2)*2)

	for _, marker := range []string{"- ", "* ", "+ "} {
		if after, found := strings.CutPrefix(rest, marker); found {
			trimmed := strings.TrimSpace(after)
			if taskBody, isDone := strings.CutPrefix(trimmed, "[x] "); isDone {
				return StyleOK.Render("☑"), indent, taskBody, true
			}
			if taskBody, isDone := strings.CutPrefix(trimmed, "[X] "); isDone {
				return StyleOK.Render("☑"), indent, taskBody, true
			}
			if taskBody, isTodo := strings.CutPrefix(trimmed, "[ ] "); isTodo {
				return StyleDim.Render("☐"), indent, taskBody, true
			}
			return StyleAccent.Render("•"), indent, trimmed, true
		}
	}
	if m := orderedListRe.FindStringSubmatch(raw); len(m) == 4 {
		return StyleAccent.Render(m[2] + "."), indent, strings.TrimSpace(m[3]), true
	}
	return "", 0, "", false
}

func looksLikeTableRow(line string) bool {
	t := strings.TrimSpace(line)
	return strings.Contains(t, "|") && len(t) >= 3
}

func splitTableCells(line string) []string {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	parts := strings.Split(t, "|")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = stripInlineMarks(strings.TrimSpace(p))
	}
	return out
}

func renderMarkdownTable(lines []string, width int) []string {
	if len(lines) == 0 {
		return nil
	}
	rows := make([][]string, 0, len(lines))
	numCols := 0
	for _, l := range lines {
		cells := splitTableCells(l)
		numCols = max(numCols, len(cells))
		rows = append(rows, cells)
	}
	if numCols == 0 {
		return nil
	}

	colW := make([]int, numCols)
	for _, r := range rows {
		for ci := range numCols {
			if ci < len(r) {
				colW[ci] = max(colW[ci], lipgloss.Width(r[ci]))
			}
		}
	}
	for ci := range colW {
		colW[ci] = max(3, colW[ci])
	}

	// Shrink wide columns proportionally to stay within width.
	sepW := (numCols - 1) * 3 // " │ "
	avail := max(numCols*3, width-sepW-2)
	totalW := 0
	for _, cw := range colW {
		totalW += cw
	}
	if totalW > avail {
		for totalW > avail {
			widest := 0
			for ci := 1; ci < numCols; ci++ {
				if colW[ci] > colW[widest] {
					widest = ci
				}
			}
			if colW[widest] <= 3 {
				break
			}
			colW[widest]--
			totalW--
		}
	}

	formatRow := func(cells []string, cellStyle lipgloss.Style) string {
		var sb strings.Builder
		sb.WriteString(" ")
		for ci := range numCols {
			if ci > 0 {
				sb.WriteString(StyleDim.Render(" │ "))
			}
			val := ""
			if ci < len(cells) {
				val = cells[ci]
			}
			sb.WriteString(cellStyle.Render(PadRight(TruncateText(val, colW[ci]), colW[ci])))
		}
		return sb.String()
	}

	out := []string{formatRow(rows[0], StyleBold)}
	var sepParts []string
	for _, cw := range colW {
		sepParts = append(sepParts, strings.Repeat("─", cw))
	}
	out = append(out, " "+StyleDim.Render(strings.Join(sepParts, "─┼─")))
	for _, r := range rows[1:] {
		out = append(out, formatRow(r, StyleText))
	}
	return out
}

func wrapStyled(text string, width int, base lipgloss.Style) []string {
	if width <= 1 {
		return []string{base.Render(text)}
	}
	rendered := text
	if base.GetBold() || base.GetForeground() != (lipgloss.NoColor{}) {
		rendered = base.Render(text)
	}
	if lipgloss.Width(rendered) <= width {
		return []string{rendered}
	}
	wrapped := ansi.Wordwrap(rendered, width, "")
	lines := strings.Split(wrapped, "\n")
	for i := range lines {
		if lipgloss.Width(lines[i]) > width {
			lines[i] = ansi.Truncate(lines[i], width, "…")
		}
	}
	return lines
}

func stripInlineMarks(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '[' {
			if closeBracket := strings.IndexByte(s[i+1:], ']'); closeBracket >= 0 {
				endIdx := i + 1 + closeBracket
				if endIdx+1 < len(s) && s[endIdx+1] == '(' {
					if closeParen := strings.IndexByte(s[endIdx+2:], ')'); closeParen >= 0 {
						sb.WriteString(s[i+1 : endIdx])
						i = endIdx + 2 + closeParen + 1
						continue
					}
				}
			}
		}
		if s[i] == '`' {
			i++
			continue
		}
		if strings.HasPrefix(s[i:], "**") || strings.HasPrefix(s[i:], "__") {
			i += 2
			continue
		}
		sb.WriteByte(s[i])
		i++
	}
	return sb.String()
}

func renderInlineMarkdown(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); {
		// Inline code span: `...`
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end >= 0 {
				code := s[i+1 : i+1+end]
				sb.WriteString(StyleInfo.Render(code))
				i = i + 1 + end + 1
				continue
			}
		}
		// Markdown link: [label](url)
		if s[i] == '[' {
			if closeBracket := strings.IndexByte(s[i+1:], ']'); closeBracket >= 0 {
				endIdx := i + 1 + closeBracket
				if endIdx+1 < len(s) && s[endIdx+1] == '(' {
					if closeParen := strings.IndexByte(s[endIdx+2:], ')'); closeParen >= 0 {
						label := s[i+1 : endIdx]
						sb.WriteString(StyleInfo.Underline(true).Render(label))
						i = endIdx + 2 + closeParen + 1
						continue
					}
				}
			}
		}
		// Bold: **...** or __...__
		if strings.HasPrefix(s[i:], "**") || strings.HasPrefix(s[i:], "__") {
			delim := s[i : i+2]
			if end := strings.Index(s[i+2:], delim); end > 0 {
				inner := s[i+2 : i+2+end]
				sb.WriteString(StyleBold.Render(inner))
				i = i + 2 + end + 2
				continue
			}
		}
		// Issue/PR reference #123 or @mention (at token boundary)
		if (s[i] == '#' || s[i] == '@') && (i == 0 || !isIdentChar(s[i-1])) {
			j := i + 1
			if s[i] == '#' {
				for j < len(s) && s[j] >= '0' && s[j] <= '9' {
					j++
				}
			} else {
				for j < len(s) && (isIdentChar(s[j]) || s[j] == '-') {
					j++
				}
			}
			if j > i+1 {
				sb.WriteString(StyleAccent.Render(s[i:j]))
				i = j
				continue
			}
		}
		sb.WriteByte(s[i])
		i++
	}
	return sb.String()
}

func isIdentChar(b byte) bool {
	r := rune(b)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || b == '_'
}
