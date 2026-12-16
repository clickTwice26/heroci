package rpc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Version is the protocol version this hero speaks.
const Version = 1

// MaxLine is the largest message accepted. Log output is sent in chunks
// well below it.
const MaxLine = 1 << 20

// Request asks the server to do one thing.
type Request struct {
	V      int             `json:"v"`
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
	// Via names the tool that sent the request for the user, such as
	// "mcp (claude-code)". It is recorded in the audit trail; it is a label,
	// not an identity: the SSH login is.
	Via string `json:"via,omitempty"`
}

// Response is one reply to a request: an event (more replies follow), or
// the final result or error.
type Response struct {
	V      int             `json:"v"`
	ID     int64           `json:"id"`
	Event  json.RawMessage `json:"event,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

func (r *Response) final() bool { return r.Event == nil }

// Error is a failed request, as sent over the wire.
type Error struct {
	Code    errcode.Code `json:"code"`
	Message string       `json:"message"`
}

// toError turns any error into its wire form. Errors without a code are
// internal: their text may describe server details, so it stays in the
// server log and the client gets a generic message.
func toError(err error) (wire *Error, internal bool) {
	if e, ok := errors.AsType[*errcode.Error](err); ok {
		return &Error{Code: e.Code, Message: e.Error()}, false
	}
	return &Error{Code: errcode.Internal, Message: "internal error; see the server log"}, true
}

// err turns a wire error back into an error with a code.
func (e *Error) err() error {
	return &errcode.Error{Code: e.Code, Message: e.Message}
}

// newScanner reads one message per line, up to MaxLine bytes.
func newScanner(r io.Reader) *bufio.Scanner {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 0, 64<<10), MaxLine)
	return s
}

// encode returns v as raw JSON.
func encode(v any) (json.RawMessage, error) {
	if v == nil {
		return json.RawMessage("null"), nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return data, nil
}

// writeLine writes v as one JSON line.
func writeLine(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}
