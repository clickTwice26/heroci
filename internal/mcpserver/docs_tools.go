package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/handbook"
	"github.com/clickTwice26/heroci/internal/schema"
)

type searchIn struct {
	Query string `json:"query" jsonschema:"words to look for, such as 'rollback health check'"`
	Limit int    `json:"limit,omitempty" jsonschema:"most results to return; default 8"`
}

type searchOut struct {
	Results []handbook.Result `json:"results"`
}

type docIn struct {
	Slug string `json:"slug" jsonschema:"page name from search_docs, such as deploy, github, cli-reference or errors"`
}

type docOut struct {
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
}

type explainIn struct {
	Code string `json:"code" jsonschema:"an error code such as HERO-E1003"`
}

type schemaIn struct {
	Name string `json:"name" jsonschema:"hero (for hero.yml) or server (for server.yml)"`
}

type schemaOut struct {
	Name   string `json:"name"`
	Schema string `json:"schema"`
}

func (h *handlers) addDocsTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "search_docs",
		Description: "Search heroci's documentation (the version installed here). Returns page sections, best first; read one with get_doc.",
		Annotations: readOnly,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
		limit := in.Limit
		if limit <= 0 || limit > 50 {
			limit = 8
		}
		results := h.opts.Book.Search(in.Query, limit)
		if results == nil {
			results = []handbook.Result{}
		}
		return nil, searchOut{Results: results}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_doc",
		Description: "Read one documentation page as Markdown.",
		Annotations: readOnly,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in docIn) (*mcp.CallToolResult, docOut, error) {
		p, ok := h.opts.Book.Page(in.Slug)
		if !ok {
			return nil, docOut{}, errcode.New(errcode.Usage, "no page %q; search_docs finds pages", in.Slug)
		}
		return nil, docOut{Slug: p.Slug, Title: p.Title, Markdown: p.Markdown}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "explain_error",
		Description: "Explain a heroci error code (HERO-Exxxx): what it means and how to fix it.",
		Annotations: readOnly,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in explainIn) (*mcp.CallToolResult, errcode.Info, error) {
		info, ok := errcode.Lookup(errcode.Code(in.Code))
		if !ok {
			return nil, errcode.Info{}, errcode.New(errcode.Usage, "unknown error code %q", in.Code)
		}
		return nil, info, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_schema",
		Description: "Get the JSON Schema of hero.yml or server.yml, to write or check those files exactly.",
		Annotations: readOnly,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in schemaIn) (*mcp.CallToolResult, schemaOut, error) {
		data, ok := schema.Get(in.Name)
		if !ok {
			return nil, schemaOut{}, errcode.New(errcode.Usage, "no schema %q: use hero or server", in.Name)
		}
		return nil, schemaOut{Name: in.Name, Schema: string(data)}, nil
	})
}
