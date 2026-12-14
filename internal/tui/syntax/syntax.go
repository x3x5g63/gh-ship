// Package syntax tokenizes source code into foreground-colored spans via Chroma.
package syntax

import (
	"hash/fnv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

// Token is one run of code sharing an optional foreground hex color.
type Token struct {
	Text  string
	Color string
}

// Highlighter colors source code lines by file path and caches tokenized results.
type Highlighter struct {
	style *chroma.Style
	cache map[uint64][][]Token
}

// New builds a Highlighter using the named Chroma style (defaults to "github-dark" or fallback).
func New(styleName string) *Highlighter {
	if styleName == "" {
		styleName = "github-dark"
	}
	st := styles.Get(styleName)
	if st == nil {
		st = styles.Fallback
	}
	return &Highlighter{
		style: st,
		cache: make(map[uint64][][]Token),
	}
}

// Lines splits code into lines of colored tokens for path.
func (h *Highlighter) Lines(path, code string) [][]Token {
	if h == nil || code == "" {
		return nil
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(path))
	_, _ = hash.Write([]byte{0})
	_, _ = hash.Write([]byte(code))
	key := hash.Sum64()

	if cached, ok := h.cache[key]; ok {
		return cached
	}
	out := h.tokenise(path, code)
	if len(h.cache) > 256 {
		clear(h.cache)
	}
	h.cache[key] = out
	return out
}

func (h *Highlighter) tokenise(path, code string) [][]Token {
	lexer := lexers.Match(path)
	if lexer == nil {
		lexer = lexers.Fallback
	}
	iter, err := chroma.Coalesce(lexer).Tokenise(nil, code)
	if err != nil {
		return plain(code)
	}
	var out [][]Token
	for _, line := range chroma.SplitTokensIntoLines(iter.Tokens()) {
		row := make([]Token, 0, len(line))
		for _, tok := range line {
			text := strings.TrimSuffix(tok.Value, "\n")
			if text == "" {
				continue
			}
			var fg string
			if c := h.style.Get(tok.Type).Colour; c.IsSet() {
				fg = c.String()
			}
			row = append(row, Token{Text: text, Color: fg})
		}
		out = append(out, row)
	}
	return out
}

func plain(code string) [][]Token {
	lines := strings.Split(code, "\n")
	out := make([][]Token, len(lines))
	for i, l := range lines {
		out[i] = []Token{{Text: l}}
	}
	return out
}

// RenderLine renders a token slice with foreground-only colors, falling back to baseStyle when unset.
func RenderLine(tokens []Token, baseStyle lipgloss.Style) string {
	if len(tokens) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, tok := range tokens {
		if tok.Color == "" {
			sb.WriteString(baseStyle.Render(tok.Text))
			continue
		}
		sb.WriteString(baseStyle.Foreground(lipgloss.Color(tok.Color)).Render(tok.Text))
	}
	return sb.String()
}
