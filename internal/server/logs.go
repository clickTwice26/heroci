package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"unicode/utf8"

	"github.com/clickTwice26/heroci/internal/store"
	"github.com/clickTwice26/heroci/internal/worker"
)

// LogsParams is the parameter of "runs.logs".
type LogsParams struct {
	ID      int64 `json:"id"`
	Attempt int   `json:"attempt,omitempty"` // 0: from the first attempt
	Follow  bool  `json:"follow,omitempty"`  // keep sending until the run is final
}

// LogEvent is one streamed piece of a run's log. A new attempt starts
// with an event that has only Attempt set.
type LogEvent struct {
	Attempt int    `json:"attempt"`
	Text    string `json:"text,omitempty"`
}

// LogsResult is the final reply to "runs.logs".
type LogsResult struct {
	Run store.Run `json:"run"` // as it was when the log ended
}

// logChunk is how much log is sent per event, well below rpc.MaxLine.
const logChunk = 32 << 10

// logs streams the log of a run. Without Follow it sends what exists and
// stops. With Follow it also waits for new output, moves on to retry
// attempts, and stops once the run is final and everything was sent.
func (a *api) logs(ctx context.Context, p LogsParams, send func(any) error) (LogsResult, error) {
	run, err := a.run(ctx, p.ID)
	if err != nil {
		return LogsResult{}, err
	}
	attempt := max(p.Attempt, 1)
	var offset int64
	announced := 0
	for {
		sent, err := a.sendNew(p.ID, attempt, &offset, &announced, false, send)
		if err != nil {
			return LogsResult{}, err
		}
		if sent {
			continue // there may be more right away
		}
		// Nothing new in this attempt's log.
		if run, err = a.run(ctx, p.ID); err != nil {
			return LogsResult{}, err
		}
		switch {
		case p.Attempt == 0 && run.Attempt > attempt:
			attempt, offset = attempt+1, 0 // the run was retried
		case !p.Follow || run.State.Final() || (p.Attempt != 0 && run.Attempt > p.Attempt):
			// The log is complete: send a last line even without its newline.
			for sent := true; sent; {
				if sent, err = a.sendNew(p.ID, attempt, &offset, &announced, true, send); err != nil {
					return LogsResult{}, err
				}
			}
			return LogsResult{Run: run}, nil
		default:
			if err := sleep(ctx, a.poll); err != nil {
				return LogsResult{}, err
			}
		}
	}
}

// sendNew sends the log output after offset, if any, and advances offset.
// When complete, the log will not grow any more, so a last line without a
// newline is sent too.
func (a *api) sendNew(runID int64, attempt int, offset *int64, announced *int, complete bool, send func(any) error) (sent bool, err error) {
	f, err := os.Open(worker.LogPath(a.logDir, runID, attempt))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // not started yet
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }() // read-only: nothing to lose

	buf := make([]byte, logChunk)
	n, err := f.ReadAt(buf, *offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	text := buf[:n]
	if !complete {
		text = completeLines(text)
	}
	if len(text) == 0 {
		return false, nil
	}
	if *announced != attempt {
		if err := send(LogEvent{Attempt: attempt}); err != nil {
			return false, err
		}
		*announced = attempt
	}
	*offset += int64(len(text))
	return true, send(LogEvent{Attempt: attempt, Text: string(text)})
}

// completeLines cuts b after its last newline, so a line still being
// written is sent once it is complete. A full chunk with no newline at all
// is sent anyway, cut before an unfinished UTF-8 character at its end.
func completeLines(b []byte) []byte {
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[:i+1]
	}
	if len(b) < logChunk {
		return nil // wait for the end of the line
	}
	for i := 1; i <= utf8.UTFMax && i <= len(b); i++ {
		if start := len(b) - i; utf8.RuneStart(b[start]) {
			if !utf8.FullRune(b[start:]) {
				return b[:start]
			}
			break
		}
	}
	return b
}
