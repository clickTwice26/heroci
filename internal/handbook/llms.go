package handbook

import (
	"fmt"
	"strings"
)

// LLMsTxt is /llms.txt (see llmstxt.org): what heroci is, and a link to
// every page as raw Markdown, for AI agents to start from. baseURL is
// where the docs are served, such as "http://127.0.0.1:7777".
func (b *Book) LLMsTxt(baseURL, version string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "# heroci %s\n\n", version)
	s.WriteString("> Fast, reliable, self-hosted CI/CD and deploys in one Go binary, `hero`. ")
	s.WriteString("Pipelines live in hero.yml; `hero serve` builds GitHub pushes and pull requests and deploys with automatic rollback; ")
	s.WriteString("the CLI controls it over SSH. Every error has a stable code (HERO-Exxxx).\n\n")
	s.WriteString("Agents: prefer `hero mcp` tools over parsing CLI output, run `hero validate` before committing hero.yml, ")
	s.WriteString("and use `hero schema` for the exact file formats.\n\n## Docs\n\n")
	for _, p := range b.pages {
		fmt.Fprintf(&s, "- [%s](%s/docs/%s.md)\n", p.Title, strings.TrimSuffix(baseURL, "/"), p.Slug)
	}
	fmt.Fprintf(&s, "\n## Optional\n\n- [Every page in one file](%s/llms-full.txt)\n", strings.TrimSuffix(baseURL, "/"))
	return s.String()
}

// LLMsFullTxt is every page, one after another, for agents that read the
// whole manual at once.
func (b *Book) LLMsFullTxt(version string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "<!-- heroci %s documentation, every page -->\n", version)
	for _, p := range b.pages {
		fmt.Fprintf(&s, "\n<!-- page: %s -->\n\n%s\n", p.Slug, strings.TrimSpace(p.Markdown))
	}
	return s.String()
}
