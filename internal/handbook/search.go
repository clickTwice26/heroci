package handbook

import (
	"slices"
	"strings"
	"unicode"
)

// Result is one section of a page that matches a search.
type Result struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`   // the page's title
	Heading string `json:"heading"` // the section's heading; "" for the page's start
	Anchor  string `json:"anchor"`  // URL fragment of the section
	Snippet string `json:"snippet"` // text around the first match
	score   int
}

// section is the text under one heading.
type section struct {
	page    Page
	heading string
	text    string
}

// Search finds the sections that contain the most of the query's words,
// best first. Words in a heading or page title count more.
func (b *Book) Search(query string, limit int) []Result {
	terms := words(query)
	if len(terms) == 0 {
		return nil
	}
	var results []Result
	for _, p := range b.pages {
		for _, s := range sections(p) {
			if r, ok := match(s, terms); ok {
				results = append(results, r)
			}
		}
	}
	slices.SortStableFunc(results, func(a, b Result) int { return b.score - a.score })
	return results[:min(limit, len(results))]
}

func match(s section, terms []string) (Result, bool) {
	text, heading, title := strings.ToLower(s.text), strings.ToLower(s.heading), strings.ToLower(s.page.Title)
	score, found := 0, 0
	for _, term := range terms {
		n := strings.Count(text, term)
		boost := 0
		if strings.Contains(heading, term) {
			boost += 5
		}
		if strings.Contains(title, term) {
			boost += 3
		}
		if n > 0 || boost > 0 {
			found++
		}
		score += min(n, 5) + boost
	}
	if found == 0 {
		return Result{}, false
	}
	score += found * 10 // sections with every word come first
	return Result{
		Slug: s.page.Slug, Title: s.page.Title, Heading: s.heading, Anchor: Anchor(s.heading),
		Snippet: snippet(s.text, terms), score: score,
	}, true
}

// sections splits a page at its "## " and "### " headings. Lines inside
// code blocks are never taken for headings.
func sections(p Page) []section {
	var out []section
	cur := section{page: p}
	var text strings.Builder
	inCode := false
	for line := range strings.Lines(p.Markdown) {
		trimmed := strings.TrimRight(line, "\n")
		if strings.HasPrefix(trimmed, "```") {
			inCode = !inCode
		}
		if h, ok := heading(trimmed); ok && !inCode {
			cur.text = text.String()
			out = append(out, cur)
			cur, text = section{page: p, heading: h}, strings.Builder{}
			continue
		}
		if !strings.HasPrefix(trimmed, "# ") {
			text.WriteString(line)
		}
	}
	cur.text = text.String()
	return append(out, cur)
}

func heading(line string) (string, bool) {
	for _, prefix := range []string{"## ", "### "} {
		if h, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimSpace(h), true
		}
	}
	return "", false
}

// markup is the Markdown punctuation snippets leave out.
var markup = strings.NewReplacer("```", " ", "`", "", "**", "", "|", " ", "---", " ")

// snippet returns about 160 characters of text around the first term.
func snippet(text string, terms []string) string {
	flat := strings.Join(strings.Fields(markup.Replace(text)), " ")
	lower := strings.ToLower(flat)
	at := -1
	for _, t := range terms {
		if i := strings.Index(lower, t); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	start := max(0, at-60)
	end := min(len(flat), start+160)
	for start > 0 && !isBoundary(flat, start) { // do not cut a UTF-8 character
		start--
	}
	for end < len(flat) && !isBoundary(flat, end) {
		end++
	}
	s := flat[start:end]
	if start > 0 {
		s = "…" + s
	}
	if end < len(flat) {
		s += "…"
	}
	return s
}

func isBoundary(s string, i int) bool { return s[i]&0xC0 != 0x80 }

// words returns the lowercase words of a query, without one-letter ones.
func words(query string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.'
	}) {
		if len(w) > 1 && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// Anchor is the URL fragment of a heading, as GitHub makes it: lowercase,
// letters, digits, '-' and '_' kept, spaces turned into '-'.
func Anchor(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}
