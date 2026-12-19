package runner

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/clickTwice26/heroci/internal/secrets"
)

// Log writes output from many jobs to one destination. Each line is
// prefixed with the job it came from, and lines are written whole, so
// output of jobs running in parallel never mixes in the middle of a line.
type Log struct {
	mu   sync.Mutex
	out  io.Writer
	mask func(string) string // hides secrets; nil hides nothing
	// added are values an action asked to hide (::add-mask::).
	added     []string
	addedMask func(string) string
}

// NewLog returns a Log writing to out.
func NewLog(out io.Writer) *Log {
	return &Log{out: out}
}

// Mask makes the log pass every line through mask before writing it, so
// secret values never reach the log. Set it before the run starts.
func (l *Log) Mask(mask func(string) string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.mask = mask
}

// AddMask hides value in every line written from now on.
func (l *Log) AddMask(value string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.added = append(l.added, value)
	l.addedMask = secrets.NewMasker(l.added).Mask
}

// hide passes line through the masks.
func (l *Log) hide(line string) string {
	if l.mask != nil {
		line = l.mask(line)
	}
	if l.addedMask != nil {
		line = l.addedMask(line)
	}
	return line
}

// Printf writes one status line with a prefix.
func (l *Log) Printf(prefix, format string, args ...any) {
	l.writeLine(prefix, fmt.Sprintf(format, args...))
}

func (l *Log) writeLine(prefix, line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.out, "%s | %s\n", prefix, l.hide(line))
}

// Relay writes lines another Log already formatted, such as a hero
// agent's, still passing each through the mask.
func (l *Log) Relay(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for line := range strings.Lines(text) {
		fmt.Fprintln(l.out, l.hide(strings.TrimSuffix(line, "\n")))
	}
}

// Writer returns an io.Writer for one job's command output. Call Flush
// when the command has finished, to write a last line without a newline.
func (l *Log) Writer(prefix string) *LineWriter {
	return &LineWriter{log: l, prefix: prefix}
}

// LineWriter collects bytes until a full line is available, then writes
// it to its Log with a prefix. It is safe for concurrent use, because
// a command's stdout and stderr may be written at the same time.
type LineWriter struct {
	log     *Log
	prefix  string
	mu      sync.Mutex
	partial []byte
}

// Write implements io.Writer.
func (w *LineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.partial = append(w.partial, p...)
	for {
		line, rest, found := bytes.Cut(w.partial, []byte("\n"))
		if !found {
			break
		}
		w.log.writeLine(w.prefix, string(bytes.TrimSuffix(line, []byte("\r"))))
		w.partial = rest
	}
	return len(p), nil
}

// Flush writes any unfinished last line.
func (w *LineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.partial) > 0 {
		w.log.writeLine(w.prefix, string(w.partial))
		w.partial = nil
	}
}
