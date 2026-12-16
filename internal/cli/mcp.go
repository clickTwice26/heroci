package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clickTwice26/heroci/internal/mcpserver"
	"github.com/clickTwice26/heroci/internal/rpc"
)

// runMCP serves the Model Context Protocol on stdin and stdout, for an AI
// agent that started hero as its tool server.
func runMCP(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("mcp")
	srv := fs.String("server", "", "hero server for the run tools: [user@]host or unix:/path (default $HERO_SERVER; none: docs and config tools only)")
	tierName := fs.String("tier", "read", "what the agent may do: read, operate (+ trigger, rerun, cancel) or production (+ freeze, unfreeze)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	tier, err := mcpserver.ParseTier(*tierName)
	if err != nil {
		return err
	}
	book, err := app.book(ctx)
	if err != nil {
		return err
	}

	opts := mcpserver.Options{Version: app.Version, Book: book, Dir: app.Dir, Allow: tier}
	remote := &remoteFlags{server: *srv}
	if firstNonEmpty(*srv, app.env("HERO_SERVER")) != "" {
		opts.Connect = func(ctx context.Context, via string) (*rpc.Client, error) {
			client, err := remote.connect(ctx, app)
			if err == nil {
				client.Via = via
			}
			return client, err
		}
	} else {
		// stdout is the protocol; notes for the user go to stderr, which
		// MCP clients show in their logs.
		fmt.Fprintln(app.Stderr, "hero mcp: no --server or HERO_SERVER: offering docs and config tools only")
	}

	t := &mcp.IOTransport{Reader: io.NopCloser(app.Stdin), Writer: nopWriteCloser{app.Stdout}}
	return mcpserver.New(opts).Run(ctx, t)
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
