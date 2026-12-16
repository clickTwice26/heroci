package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"io"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Client sends requests over one connection, one at a time.
// It is not safe for concurrent use.
type Client struct {
	Via     string // sent with every request; see Request.Via
	conn    io.ReadWriteCloser
	scanner *bufio.Scanner
	nextID  int64
}

// NewClient returns a client that owns conn and closes it on Close.
func NewClient(conn io.ReadWriteCloser) *Client {
	return &Client{conn: conn, scanner: newScanner(conn)}
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

// Call sends a request and decodes its result into result (if not nil).
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	return c.Stream(ctx, method, params, nil, result)
}

// Stream is Call for a request that streams events: onEvent is called
// for each one, in order, before the result arrives. If onEvent fails,
// the connection is closed, which tells the server to stop.
func (c *Client) Stream(ctx context.Context, method string, params any, onEvent func(json.RawMessage) error, result any) error {
	// Reads block; closing the connection is the only way to stop them.
	stop := context.AfterFunc(ctx, func() { _ = c.conn.Close() })
	defer stop()

	err := c.roundTrip(method, params, onEvent, result)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (c *Client) roundTrip(method string, params any, onEvent func(json.RawMessage) error, result any) error {
	c.nextID++
	raw, err := encode(params)
	if err != nil {
		return err
	}
	req := Request{V: Version, ID: c.nextID, Method: method, Params: raw, Via: c.Via}
	if err := writeLine(c.conn, req); err != nil {
		return errcode.Wrap(errcode.ServerUnreachable, err, "send request to the server")
	}

	for {
		reply, err := c.read()
		if err != nil {
			return err
		}
		if reply.ID != req.ID && reply.Error == nil {
			return errcode.New(errcode.Protocol, "reply for request %d, expected %d", reply.ID, req.ID)
		}
		if !reply.final() {
			if onEvent == nil {
				return errcode.New(errcode.Protocol, "unexpected event for %s", method)
			}
			if err := onEvent(reply.Event); err != nil {
				_ = c.conn.Close()
				return err
			}
			continue
		}
		if reply.Error != nil {
			return reply.Error.err()
		}
		if result != nil {
			if err := json.Unmarshal(reply.Result, result); err != nil {
				return errcode.Wrap(errcode.Protocol, err, "decode result of %s", method)
			}
		}
		return nil
	}
}

func (c *Client) read() (Response, error) {
	if !c.scanner.Scan() {
		err := c.scanner.Err()
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return Response{}, errcode.Wrap(errcode.ServerUnreachable, err, "the server closed the connection")
	}
	var reply Response
	if err := json.Unmarshal(c.scanner.Bytes(), &reply); err != nil {
		return reply, errcode.Wrap(errcode.Protocol, err, "reply is not valid JSON")
	}
	if reply.V != Version {
		return reply, errcode.New(errcode.Protocol, "server speaks protocol version %d, this hero speaks %d", reply.V, Version)
	}
	if reply.Event == nil && reply.Result == nil && reply.Error == nil {
		return reply, errcode.New(errcode.Protocol, "empty reply")
	}
	return reply, nil
}
