package notify

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/clickTwice26/heroci/internal/store"
)

// fakeSMTP accepts one mail without TLS and sends what the client said.
func fakeSMTP(t *testing.T) (addr string, said <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	out := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var all strings.Builder
		defer func() { out <- all.String() }()
		fmt.Fprint(conn, "220 fake\r\n")
		data := false
		for lines := bufio.NewScanner(conn); lines.Scan(); {
			line := lines.Text()
			all.WriteString(line + "\n")
			switch {
			case data && line != ".":
			case line == "DATA":
				data = true
				fmt.Fprint(conn, "354 go\r\n")
			case strings.HasPrefix(line, "EHLO"):
				fmt.Fprint(conn, "250-fake\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(line, "AUTH"):
				fmt.Fprint(conn, "235 ok\r\n")
			case line == "QUIT":
				fmt.Fprint(conn, "221 bye\r\n")
				return
			default:
				data = false
				fmt.Fprint(conn, "250 ok\r\n")
			}
		}
	}()
	return ln.Addr().String(), out
}

func TestEmail(t *testing.T) {
	addr, said := fakeSMTP(t)
	m := Email{Server: addr, Username: "hero", Password: "pw", From: "ci@example.com", To: []string{"a@example.com", "b@example.com"}}
	if err := m.Send(context.Background(), event(store.EventDeployFailed)); err != nil {
		t.Fatal(err)
	}
	got := <-said
	for _, want := range []string{
		"MAIL FROM:<ci@example.com>", "RCPT TO:<a@example.com>", "RCPT TO:<b@example.com>",
		"Subject: acme/app: deploy to production failed\n", "health check failed",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the mail server was not told %q:\n%s", want, got)
		}
	}
}

func TestEmailHeadersCannotBeInjected(t *testing.T) {
	e := event(store.EventDeployFailed)
	e.Env = "x\r\nBcc: spy@example.com"
	headers, _, _ := strings.Cut(string(Email{From: "a@b.c"}.message(e, time.Now())), "\r\n\r\n")
	if strings.Contains(headers, "\nBcc:") {
		t.Errorf("headers:\n%s", headers)
	}
}
