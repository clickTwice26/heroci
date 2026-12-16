// Package docs holds heroci's user documentation, embedded in the binary so
// `hero docs` and `hero mcp` always match the installed version and work
// offline.
package docs

import "embed"

// Files are the documentation pages: one Markdown file per page, whose
// first line is "# Title".
//
//go:embed *.md
var Files embed.FS
