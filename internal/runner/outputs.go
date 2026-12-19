package runner

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// maxOutputs bounds what a job may hand on to later jobs. Outputs are for
// versions, names and flags, not files: those are artifacts.
const maxOutputs = 1 << 20

// outputName is what a job output may be called: it becomes part of an
// environment variable name.
var outputName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// outputFile is the file a job's steps write outputs to, $HERO_OUTPUT. It
// lives in a directory of its own, outside the checkout, which the job's
// container mounts.
type outputFile struct {
	dir, path string
}

func newOutputFile() (*outputFile, error) {
	dir, err := os.MkdirTemp("", "hero-job-")
	if err != nil {
		return nil, fmt.Errorf("create the job's output file: %w", err)
	}
	// The job's container may run as another user than heroci; the
	// directory name is random and the job's own steps write here.
	if err := os.Chmod(dir, 0o777); err != nil { //nolint:gosec // see above
		_ = os.RemoveAll(dir)
		return nil, err
	}
	path := filepath.Join(dir, "output")
	if err := os.WriteFile(path, nil, 0o666); err != nil { //nolint:gosec // written by the job's steps
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return &outputFile{dir: dir, path: path}, nil
}

// read returns the outputs written, and removes the file.
func (o *outputFile) read() (map[string]string, error) {
	defer func() { _ = os.RemoveAll(o.dir) }()
	f, err := os.Open(o.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxOutputs+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxOutputs {
		return nil, fmt.Errorf("$HERO_OUTPUT is larger than %d bytes; keep files as artifacts", maxOutputs)
	}
	return parseOutputs(data)
}

// parseOutputs reads lines of "name=value", or a value over several lines
// between "name<<DELIMITER" and a line "DELIMITER", the format of GitHub
// Actions' $GITHUB_OUTPUT. A name written twice keeps its last value.
func parseOutputs(data []byte) (map[string]string, error) {
	out := map[string]string{}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 0, 64*1024), maxOutputs+1)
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
				return nil, fmt.Errorf("$HERO_OUTPUT line %d: %q has no closing line %q", n, heredocName, delimiter)
			}
			name, value = heredocName, strings.Join(body, "\n")
		} else if !single {
			return nil, fmt.Errorf("$HERO_OUTPUT line %d: write name=value", n)
		}
		if !outputName.MatchString(name) {
			return nil, fmt.Errorf("$HERO_OUTPUT line %d: %q is not a valid output name (letters, digits, '_' and '-')", n, name)
		}
		out[name] = value
	}
	return out, lines.Err()
}
