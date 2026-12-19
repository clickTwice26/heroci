package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/handbook"
	"github.com/clickTwice26/heroci/internal/rpc"
)

// Tier is how much an agent may do.
type Tier int

// Tiers, each including the ones before it.
const (
	Read       Tier = iota // docs, config checks, runs, logs, deploys
	Operate                // + trigger, rerun and cancel runs
	Production             // + freeze and unfreeze environments
)

// ParseTier reads "read", "operate" or "production".
func ParseTier(s string) (Tier, error) {
	switch s {
	case "read", "":
		return Read, nil
	case "operate":
		return Operate, nil
	case "production":
		return Production, nil
	}
	return Read, errcode.New(errcode.Usage, "unknown tier %q: use read, operate or production", s)
}

// Options configure the server.
type Options struct {
	Version string
	Book    *handbook.Book
	Dir     string // the project directory: hero.yml paths are relative to it
	Allow   Tier
	// Connect opens a connection to hero serve. via labels the requests in
	// the audit trail. Nil: only the offline tools are offered.
	Connect func(ctx context.Context, via string) (*rpc.Client, error)
}

// New builds the MCP server with the tools, resources and prompts that
// opts allows.
func New(opts Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "heroci", Version: opts.Version}, &mcp.ServerOptions{
		Instructions: instructions(opts),
	})
	h := &handlers{opts: opts}
	h.addDocsTools(s)
	h.addConfigTools(s)
	h.addMigrateTools(s)
	h.addResources(s)
	h.addPrompts(s)
	if opts.Connect != nil {
		h.addRunTools(s)
		h.addCompareTool(s)
		if opts.Allow >= Operate {
			h.addOperateTools(s)
		}
		if opts.Allow >= Production {
			h.addProductionTools(s)
		}
	}
	return s
}

func instructions(opts Options) string {
	tiers := []string{"read"}
	if opts.Allow >= Operate {
		tiers = append(tiers, "operate")
	}
	if opts.Allow >= Production {
		tiers = append(tiers, "production")
	}
	return "heroci is a self-hosted CI/CD and deploy tool. Search the docs (search_docs, get_doc) before guessing; " +
		"validate hero.yml with validate_config before committing it; to debug a run, use get_run then get_logs. " +
		"Every error has a code (HERO-Exxxx) that explain_error explains. Allowed tiers: " + strings.Join(tiers, ", ") + "."
}

// handlers holds what every tool needs.
type handlers struct {
	opts Options
}

// call makes one request to hero serve, over a connection of its own,
// labelled with the MCP client's name.
func (h *handlers) call(ctx context.Context, req *mcp.CallToolRequest, method string, params, result any) error {
	client, err := h.opts.Connect(ctx, via(req))
	if err != nil {
		return explain(err)
	}
	defer func() { _ = client.Close() }()
	return explain(client.Call(ctx, method, params, result))
}

// via names the MCP client in the audit trail, such as "mcp (claude-code)".
func via(req *mcp.CallToolRequest) string {
	name := "unknown client"
	if req != nil && req.Session != nil {
		if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil && p.ClientInfo.Name != "" {
			name = p.ClientInfo.Name
		}
	}
	return "mcp (" + name + ")"
}

// explain puts an error's code in front and its fix after, so the agent
// can act on it without another call.
func explain(err error) error {
	if err == nil {
		return nil
	}
	e, ok := errors.AsType[*errcode.Error](err)
	if !ok {
		return err
	}
	if info, found := errcode.Lookup(e.Code); found {
		return fmt.Errorf("%s: %w\nHow to fix: %s", e.Code, err, info.Help)
	}
	return fmt.Errorf("%s: %w", e.Code, err)
}

func boolPtr(b bool) *bool { return &b }

// readOnly marks tools that change nothing.
var readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)}
