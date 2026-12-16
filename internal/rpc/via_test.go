package rpc

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
)

func TestActor(t *testing.T) {
	if got := Actor(context.Background()); got != "cli" {
		t.Errorf("no via: %q", got)
	}
	if got := Actor(withVia(context.Background(), "mcp (claude-code)")); got != "cli/mcp (claude-code)" {
		t.Errorf("via: %q", got)
	}
	forged := Actor(withVia(context.Background(), "x\nrun 9 cancelled by admin"+strings.Repeat("!", 100)))
	if strings.Contains(forged, "\n") || len(forged) > len("cli/")+maxVia {
		t.Errorf("unclean via: %q", forged)
	}
}

func TestViaCrossesTheWire(t *testing.T) {
	serverSide, clientSide := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = Serve(ctx, serverSide, func(ctx context.Context, _ string, _ json.RawMessage, _ func(any) error) (any, error) {
			return Actor(ctx), nil
		}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	client := NewClient(clientSide)
	defer func() { _ = client.Close() }()
	client.Via = "mcp (test)"
	var actor string
	if err := client.Call(ctx, "who", nil, &actor); err != nil || actor != "cli/mcp (test)" {
		t.Errorf("actor = %q, %v", actor, err)
	}
}
