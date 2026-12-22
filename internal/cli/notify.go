package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/server"
)

// runNotify is `hero notify`: the channels and how delivery is going, or
// a test message to one of them.
func runNotify(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("notify")
	remote := addRemoteFlags(fs)
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	list := len(args) == 0 || (len(args) == 1 && args[0] == "list")
	if !list && (len(args) != 2 || args[0] != "test") {
		return errcode.New(errcode.Usage, "usage: hero notify [list | test CHANNEL]")
	}
	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if !list {
		if err := client.Call(ctx, "notify.test", server.NotifyTestParams{Channel: args[1]}, nil); err != nil {
			return err
		}
		if remote.json {
			return writeJSON(app, map[string]string{"channel": args[1], "result": "sent"})
		}
		fmt.Fprintf(app.Stdout, "test message sent to %s\n", args[1])
		return nil
	}
	var channels []server.NotifyChannel
	if err := client.Call(ctx, "notify.list", nil, &channels); err != nil {
		return err
	}
	if remote.json {
		return writeJSON(app, channels)
	}
	if len(channels) == 0 {
		fmt.Fprintln(app.Stdout, "no channels; add notify: to server.yml (hero docs --print notifications)")
	}
	for _, c := range channels {
		fmt.Fprintf(app.Stdout, "%-16s %-8s %s\n", c.Name, c.Type, channelState(c))
	}
	return nil
}

func channelState(c server.NotifyChannel) string {
	state := "nothing sent yet"
	if c.LastSent > 0 {
		state = "last sent " + time.UnixMilli(c.LastSent).Format(time.DateTime)
	}
	if c.Pending > 0 {
		state += fmt.Sprintf(", %d waiting", c.Pending)
	}
	if c.LastError != "" {
		state += ", last error: " + c.LastError
	}
	if len(c.Events) > 0 {
		state += "  (" + strings.Join(c.Events, ", ") + ")"
	}
	return state
}
