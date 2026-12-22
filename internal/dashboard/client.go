package dashboard

import (
	"context"
	"sync"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
)

// callTimeout limits one request: a connection that died while the
// computer slept would otherwise block for minutes.
const callTimeout = 20 * time.Second

// Connect opens a connection to the server.
type Connect func(ctx context.Context) (*rpc.Client, error)

// sharedClient keeps one connection open for the pages, since a new SSH
// connection takes about a second.
type sharedClient struct {
	connect Connect
	mu      sync.Mutex
	client  *rpc.Client // nil: not connected
}

// call sends a request that only reads. If the kept connection turns out
// to be broken, it connects again and retries once.
func (c *sharedClient) call(ctx context.Context, method string, params, result any) error {
	// A closed browser tab must not break the connection for the others.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	reused := c.client != nil
	err := c.try(ctx, method, params, result)
	if err != nil && c.client == nil && reused {
		err = c.try(ctx, method, params, result)
	}
	return err
}

func (c *sharedClient) try(ctx context.Context, method string, params, result any) error {
	if c.client == nil {
		client, err := c.connect(ctx)
		if err != nil {
			return err
		}
		c.client = client
	}
	err := c.client.Call(ctx, method, params, result)
	if err != nil && !answered(err) {
		_ = c.client.Close()
		c.client = nil
	}
	return err
}

// answered tells whether err is the server's own answer (such as "run not
// found"), which leaves the connection usable.
func answered(err error) bool {
	code, ok := errcode.Of(err)
	return ok && code != errcode.ServerUnreachable && code != errcode.Protocol
}
