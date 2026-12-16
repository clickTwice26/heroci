package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// testHandler knows: "echo" (returns params), "count" (streams 1..n),
// "fail" (coded error), "crash" (uncoded error), "wait" (until hang-up).
func testHandler(hungUp chan<- struct{}) Handler {
	return func(ctx context.Context, method string, params json.RawMessage, send func(any) error) (any, error) {
		switch method {
		case "echo":
			return params, nil
		case "count":
			var n int
			_ = json.Unmarshal(params, &n)
			for i := 1; i <= n; i++ {
				if err := send(i); err != nil {
					return nil, err
				}
			}
			return "done", nil
		case "fail":
			return nil, errcode.New(errcode.RunNotFound, "run 7 not found")
		case "crash":
			return nil, errors.New("disk /dev/sda1 on fire")
		case "wait":
			<-ctx.Done()
			hungUp <- struct{}{}
			return nil, ctx.Err()
		}
		return nil, errcode.New(errcode.UnsupportedRequest, "unknown method %q", method)
	}
}

func pair(t *testing.T) (*Client, chan struct{}) {
	t.Helper()
	server, client := net.Pipe()
	hungUp := make(chan struct{}, 1)
	go func() { _ = Serve(context.Background(), server, testHandler(hungUp), quiet); _ = server.Close() }()
	c := NewClient(client)
	t.Cleanup(func() { _ = c.Close() })
	return c, hungUp
}

func TestCall(t *testing.T) {
	c, _ := pair(t)
	ctx := context.Background()

	var got map[string]int
	if err := c.Call(ctx, "echo", map[string]int{"id": 42}, &got); err != nil || got["id"] != 42 {
		t.Fatalf("echo = %v, %v", got, err)
	}
	// The same connection serves the next request.
	if err := c.Call(ctx, "echo", 1, nil); err != nil {
		t.Fatal(err)
	}
}

func TestErrorsKeepTheirCode(t *testing.T) {
	c, _ := pair(t)
	ctx := context.Background()

	err := c.Call(ctx, "fail", nil, nil)
	if code, _ := errcode.Of(err); code != errcode.RunNotFound || !strings.Contains(err.Error(), "run 7") {
		t.Errorf("fail: %v (code %s)", err, code)
	}
	err = c.Call(ctx, "crash", nil, nil)
	if code, _ := errcode.Of(err); code != errcode.Internal || strings.Contains(err.Error(), "sda1") {
		t.Errorf("crash must give a generic internal error, got %v", err)
	}
	err = c.Call(ctx, "nope", nil, nil)
	if code, _ := errcode.Of(err); code != errcode.UnsupportedRequest {
		t.Errorf("unknown method: %v", err)
	}
}

func TestStream(t *testing.T) {
	c, _ := pair(t)
	var events []int
	var result string
	err := c.Stream(context.Background(), "count", 3, func(raw json.RawMessage) error {
		var i int
		err := json.Unmarshal(raw, &i)
		events = append(events, i)
		return err
	}, &result)
	if err != nil || fmt.Sprint(events) != "[1 2 3]" || result != "done" {
		t.Errorf("events %v, result %q, err %v", events, result, err)
	}
}

func TestHangUpCancelsTheHandler(t *testing.T) {
	c, hungUp := pair(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	if err := c.Call(ctx, "wait", nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Call = %v, want context.Canceled", err)
	}
	select {
	case <-hungUp:
	case <-time.After(5 * time.Second):
		t.Fatal("handler was not told the client hung up")
	}
}

// raw sends lines to a server and returns its replies.
func raw(t *testing.T, lines ...string) []Response {
	t.Helper()
	server, client := net.Pipe()
	go func() { _ = Serve(context.Background(), server, testHandler(nil), quiet); _ = server.Close() }()
	go func() {
		for _, l := range lines {
			_, _ = io.WriteString(client, l+"\n")
		}
	}()
	var replies []Response
	scanner := newScanner(client)
	for len(replies) < len(lines) && scanner.Scan() {
		var r Response
		if err := json.Unmarshal(scanner.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, r)
	}
	_ = client.Close()
	return replies
}

func TestServerRejectsBadInput(t *testing.T) {
	replies := raw(t, `{"v":2,"id":1,"method":"echo"}`, `not json`)
	if len(replies) != 2 {
		t.Fatalf("replies = %+v", replies)
	}
	for i, r := range replies {
		if r.Error == nil || r.Error.Code != errcode.Protocol {
			t.Errorf("reply %d = %+v, want a protocol error", i, r)
		}
	}
}

func FuzzServe(f *testing.F) {
	f.Add(`{"v":1,"id":1,"method":"echo","params":{"a":1}}`)
	f.Add(`{"v":1,"id":2,"method":"count","params":3}`)
	f.Add(`{"v":1}`)
	f.Add(`[]`)
	f.Fuzz(func(t *testing.T, line string) {
		server, client := net.Pipe()
		done := make(chan struct{})
		go func() {
			_ = Serve(context.Background(), server, testHandler(make(chan struct{}, 1)), quiet)
			_ = server.Close()
			close(done)
		}()
		go func() { _, _ = io.Copy(io.Discard, client) }()
		_, _ = io.WriteString(client, strings.ReplaceAll(line, "\n", " ")+"\n")
		_ = client.Close()
		<-done
	})
}
