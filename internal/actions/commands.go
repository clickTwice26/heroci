package actions

import (
	"bytes"
	"io"
	"strings"
	"sync"
)

// commandWriter reads the workflow commands an action prints, such as
// "::add-mask::value" and "::error file=x::message", and writes the rest
// of its output to out, a line at a time. Safe for concurrent use:
// stdout and stderr write to it at once.
type commandWriter struct {
	out  io.Writer
	mask func(value string)
	// outputs and state collect the old ::set-output and ::save-state
	// commands, which some actions still use.
	outputs, state map[string]string

	mu      sync.Mutex
	partial []byte
	stopped string // ::stop-commands:: token; "" when commands are read
}

func newCommandWriter(out io.Writer, mask func(string)) *commandWriter {
	return &commandWriter{out: out, mask: mask, outputs: map[string]string{}, state: map[string]string{}}
}

// Write implements io.Writer.
func (w *commandWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.partial = append(w.partial, p...)
	for {
		i := bytes.IndexByte(w.partial, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := strings.TrimSuffix(string(w.partial[:i]), "\r")
		w.partial = w.partial[i+1:]
		if err := w.line(line); err != nil {
			return len(p), err
		}
	}
}

// Flush handles a last line without a newline.
func (w *commandWriter) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.partial) == 0 {
		return nil
	}
	line := string(w.partial)
	w.partial = nil
	return w.line(line)
}

func (w *commandWriter) line(line string) error {
	name, props, value, ok := parseCommand(line)
	if !ok {
		return w.print(line)
	}
	if w.stopped != "" {
		if name == w.stopped {
			w.stopped = ""
			return nil
		}
		return w.print(line)
	}
	switch name {
	case "add-mask":
		if value != "" {
			w.mask(value)
		}
		return nil
	case "set-output":
		w.outputs[props["name"]] = value
		return nil
	case "save-state":
		w.state[props["name"]] = value
		return nil
	case "stop-commands":
		w.stopped = value
		return nil
	case "debug", "echo", "add-matcher", "remove-matcher":
		return nil
	case "group":
		return w.print("▸ " + value)
	case "endgroup":
		return nil
	case "error", "warning", "notice":
		where := props["file"]
		if where != "" && props["line"] != "" {
			where += ":" + props["line"]
		}
		if where != "" {
			where = " " + where
		}
		return w.print(name + where + ": " + value)
	case "set-env", "add-path":
		return w.print("! ::" + name + ":: is disabled, as on GitHub; write to $GITHUB_ENV or $GITHUB_PATH")
	}
	return w.print(line)
}

func (w *commandWriter) print(line string) error {
	_, err := io.WriteString(w.out, line+"\n")
	return err
}

// parseCommand reads "::name key=value,key=value::message".
func parseCommand(line string) (name string, props map[string]string, value string, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimLeft(line, " \t"), "::")
	if !found {
		return "", nil, "", false
	}
	head, value, found := strings.Cut(rest, "::")
	if !found {
		return "", nil, "", false
	}
	name, args, _ := strings.Cut(head, " ")
	if name == "" {
		return "", nil, "", false
	}
	props = map[string]string{}
	for _, kv := range strings.Split(args, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(kv), "="); ok {
			props[k] = unescapeProperty(v)
		}
	}
	return name, props, unescapeData(value), true
}

var (
	dataEscapes     = strings.NewReplacer("%0D", "\r", "%0A", "\n", "%25", "%")
	propertyEscapes = strings.NewReplacer("%0D", "\r", "%0A", "\n", "%3A", ":", "%2C", ",", "%25", "%")
)

func unescapeData(s string) string     { return dataEscapes.Replace(s) }
func unescapeProperty(s string) string { return propertyEscapes.Replace(s) }
