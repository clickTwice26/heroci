package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/schema"
)

const docsURI = "heroci://docs/"

// addResources offers every docs page and schema, for clients that let the
// user attach them to a conversation.
func (h *handlers) addResources(s *mcp.Server) {
	for _, p := range h.opts.Book.Pages() {
		s.AddResource(&mcp.Resource{
			URI: docsURI + p.Slug, Name: p.Slug, Title: p.Title, MIMEType: "text/markdown",
			Description: "heroci documentation: " + p.Title,
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: docsURI + p.Slug, MIMEType: "text/markdown", Text: p.Markdown}}}, nil
		})
	}
	for _, name := range schema.Names {
		uri := "heroci://schema/" + name
		data, _ := schema.Get(name)
		s.AddResource(&mcp.Resource{
			URI: uri, Name: name + ".schema.json", MIMEType: "application/schema+json",
			Description: fmt.Sprintf("JSON Schema of %s.yml", name),
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/schema+json", Text: string(data)}}}, nil
		})
	}
}

// addPrompts offers ready-made tasks a user can pick in their client.
func (h *handlers) addPrompts(s *mcp.Server) {
	s.AddPrompt(&mcp.Prompt{
		Name:        "debug_run",
		Description: "Find out why a heroci run failed and propose a fix.",
		Arguments:   []*mcp.PromptArgument{{Name: "run", Description: "the run number", Required: true}},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		run := strings.TrimSpace(req.Params.Arguments["run"])
		text := "Run " + run + " of heroci failed. Use get_run to see its audit trail, then get_logs with grep " +
			"'error|FAIL|panic|exit status' and a tail of 100 to find the failing step. If an error code (HERO-Exxxx) " +
			"appears, use explain_error. Explain the cause in two or three sentences and propose a fix to the code or " +
			"hero.yml; validate hero.yml with validate_config if you change it. Do not rerun unless I ask."
		return &mcp.GetPromptResult{
			Description: "Debug run " + run,
			Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
		}, nil
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        "migrate_github_actions",
		Description: "Move this repository from GitHub Actions to heroci.",
	}, func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		text := "Move this repository's CI from GitHub Actions to heroci. Use convert_github_actions to convert " +
			".github/workflows, and read get_doc migrate. Write the yaml it returns to hero.yml, then work through " +
			"every report item of kind manual: replace the failing TODO steps with commands, rewrite conditions " +
			"that became if: false, and list the secrets I must add with hero secrets set. Check hero.yml with " +
			"validate_config and plan_pipeline. Leave the GitHub workflows in place, and tell me what you could not finish."
		return &mcp.GetPromptResult{
			Description: "Migrate from GitHub Actions",
			Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
		}, nil
	})
}
