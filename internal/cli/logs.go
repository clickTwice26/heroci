package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/rpc"
	"github.com/clickTwice26/heroci/internal/server"
	"github.com/clickTwice26/heroci/internal/state"
	"github.com/clickTwice26/heroci/internal/store"
)

func runLogs(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("logs")
	remote := addRemoteFlags(fs)
	follow := fs.Bool("f", false, "follow: print new output until the run finishes, and exit 1 if it did not succeed")
	attempt := fs.Int("attempt", 0, "show only this attempt (default: every attempt)")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	id, err := parseRunID(args)
	if err != nil {
		return err
	}

	client, err := remote.connect(ctx, app)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	run, err := streamLogs(ctx, app, client, server.LogsParams{ID: id, Attempt: *attempt, Follow: *follow}, remote.json)
	if err != nil || !*follow {
		return err
	}
	return runOutcome(run)
}

// streamLogs prints a run's log as the server sends it, and returns the
// run as it was at the end. With asJSON, every event is printed as one
// JSON line, followed by the final result.
func streamLogs(ctx context.Context, app *App, client *rpc.Client, p server.LogsParams, asJSON bool) (store.Run, error) {
	var res server.LogsResult
	err := client.Stream(ctx, "runs.logs", p, func(raw json.RawMessage) error {
		if asJSON {
			_, err := fmt.Fprintf(app.Stdout, "%s\n", raw)
			return err
		}
		var ev server.LogEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return errcode.Wrap(errcode.Protocol, err, "decode log event")
		}
		if ev.Text == "" {
			if ev.Attempt > 1 {
				_, err := fmt.Fprintf(app.Stdout, "──── attempt %d ────\n", ev.Attempt)
				return err
			}
			return nil
		}
		_, err := io.WriteString(app.Stdout, ev.Text)
		return err
	}, &res)
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return res.Run, nil // Ctrl-C: the user stopped watching; nothing failed
	}
	if err == nil && asJSON {
		var line []byte
		if line, err = json.Marshal(res); err == nil { // one line, like the events
			_, err = fmt.Fprintf(app.Stdout, "%s\n", line)
		}
	}
	return res.Run, err
}

// runOutcome turns a finished run into the command's result, so scripts
// can use the exit code: 0 when it succeeded (or was skipped).
func runOutcome(run store.Run) error {
	switch run.State {
	case state.Success, state.Skipped, "": // "" when the user stopped watching
		return nil
	case state.Failed:
		return errcode.New(errcode.RunFailed, "run %d failed: %s", run.ID, run.Error)
	default:
		return errcode.New(errcode.RunFailed, "run %d ended %s", run.ID, run.State)
	}
}
