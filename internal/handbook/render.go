package handbook

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markdown renders GitHub-flavoured Markdown. It keeps goldmark's safe
// default: raw HTML is dropped and dangerous link schemes are refused, so
// a page can never carry a script (ADR 0004).
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(pageLinks{}, 100))),
)

// HTML renders a page's Markdown as an HTML fragment.
func HTML(p Page) (string, error) {
	var out bytes.Buffer
	if err := markdown.Convert([]byte(p.Markdown), &out); err != nil {
		return "", err
	}
	return out.String(), nil
}

// pageLinks gives headings the IDs search results link to, and turns links
// between pages ("deploy.md#health-checks") into web UI paths
// ("/docs/deploy#health-checks").
type pageLinks struct{}

func (pageLinks) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Heading:
			n.SetAttributeString("id", []byte(Anchor(plainText(n, source))))
		case *ast.Link:
			n.Destination = []byte(pageURL(string(n.Destination)))
		}
		return ast.WalkContinue, nil
	})
}

// pageURL rewrites a relative link to another page; others are unchanged.
func pageURL(dest string) string {
	file, fragment, _ := strings.Cut(dest, "#")
	if strings.Contains(file, ":") || strings.Contains(file, "/") || !strings.HasSuffix(file, ".md") {
		return dest // absolute URL, or outside the docs (../README.md)
	}
	url := "/docs/" + strings.TrimSuffix(file, ".md")
	if fragment != "" {
		url += "#" + fragment
	}
	return url
}

func plainText(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if t, ok := c.(*ast.Text); ok {
				b.Write(t.Segment.Value(source))
			}
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}
