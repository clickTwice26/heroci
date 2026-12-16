package rpc

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Handler answers one request. send streams an event before the result;
// it fails once the client is gone. Returning an error with a code from
// package errcode shows that code to the user.
type Handler func(ctx context.Context, method string, params json.RawMessage, send func(event any) error) (result any, err error)

// Serve answers requests read from conn until the client hangs up or ctx
// is done. ctx passed to h is cancelled as soon as the client hangs up, so
// a long stream stops when nobody is reading it.
func Serve(ctx context.Context, conn io.ReadWriter, h Handler, logger *slog.Logger) error {
	ctx, hangUp := context.WithCancel(ctx)
	defer hangUp()

	requests := make(chan Request)
	readErr := make(chan error, 1)
	go func() {
		defer hangUp()
		readErr <- readRequests(ctx, conn, requests)
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-readErr:
			return err
		case req := <-requests:
			if err := answer(ctx, conn, req, h, logger); err != nil {
				return err // the client is gone
			}
		}
	}
}

// readRequests decodes lines into requests until EOF. A line that is not
// a request is answered with a protocol error and the connection closes:
// after garbage, nothing that follows can be trusted.
func readRequests(ctx context.Context, conn io.ReadWriter, out chan<- Request) error {
	scanner := newScanner(conn)
	for scanner.Scan() {
		var req Request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			return writeLine(conn, Response{V: Version, Error: &Error{Code: errcode.Protocol, Message: "request is not valid JSON"}})
		}
		select {
		case out <- req:
		case <-ctx.Done():
			return nil
		}
	}
	return scanner.Err()
}

func answer(ctx context.Context, w io.Writer, req Request, h Handler, logger *slog.Logger) error {
	reply := Response{V: Version, ID: req.ID}
	if req.V != Version {
		reply.Error = &Error{Code: errcode.Protocol, Message: "unsupported protocol version; upgrade hero on the older side"}
		return writeLine(w, reply)
	}

	send := func(event any) error {
		data, err := encode(event)
		if err != nil {
			return err
		}
		return writeLine(w, Response{V: Version, ID: req.ID, Event: data})
	}
	result, err := h(withVia(ctx, req.Via), req.Method, req.Params, send)
	if err == nil {
		reply.Result, err = encode(result)
	}
	if err != nil {
		var internal bool
		reply.Error, internal = toError(err)
		if internal {
			logger.Error("rpc request failed", "method", req.Method, "err", err)
		}
	}
	return writeLine(w, reply)
}
