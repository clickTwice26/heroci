package actions

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"
)

// MaxFileCommand bounds what one file such as $GITHUB_OUTPUT may hold.
// Outputs and variables are for versions, names and flags, not files.
const MaxFileCommand = 1 << 20

// ParseFile reads a file in the format of $GITHUB_OUTPUT, $GITHUB_ENV and
// $GITHUB_STATE: lines of "name=value", or a value over several lines
// between "name<<DELIMITER" and a line "DELIMITER". A name written twice
// keeps its last value. label names the file in errors; valid checks
// names.
func ParseFile(label string, data []byte, valid func(name string) bool) (map[string]string, error) {
	out := map[string]string{}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 0, 64*1024), MaxFileCommand+1)
	n := 0
	for lines.Scan() {
		n++
		line := strings.TrimSuffix(lines.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, value, single := strings.Cut(line, "=")
		heredocName, delimiter, multi := strings.Cut(line, "<<")
		if multi && (!single || len(heredocName) < len(name)) {
			var body []string
			closed := false
			for lines.Scan() {
				n++
				l := strings.TrimSuffix(lines.Text(), "\r")
				if l == delimiter {
					closed = true
					break
				}
				body = append(body, l)
			}
			if !closed || delimiter == "" {
				return nil, fmt.Errorf("%s line %d: %q has no closing line %q", label, n, heredocName, delimiter)
			}
			name, value = heredocName, strings.Join(body, "\n")
		} else if !single {
			return nil, fmt.Errorf("%s line %d: write name=value", label, n)
		}
		if !valid(name) {
			return nil, fmt.Errorf("%s line %d: %q is not a valid name", label, n, name)
		}
		out[name] = value
	}
	return out, lines.Err()
}
