package runner

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/clickTwice26/heroci/internal/actions"
)

// maxOutputs bounds what a job may hand on to later jobs. Outputs are for
// versions, names and flags, not files: those are artifacts.
const maxOutputs = actions.MaxFileCommand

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

// size is how much has been written so far, or -1 if unknown.
func (o *outputFile) size() int64 {
	if o == nil {
		return -1
	}
	fi, err := os.Stat(o.path)
	if err != nil {
		return -1
	}
	return fi.Size()
}

// since reads the outputs written after offset: a step's own. A step
// that rewrote the file (> rather than >>) wrote all of it.
func (o *outputFile) since(offset int64) (map[string]string, error) {
	data, err := os.ReadFile(o.path)
	if err != nil {
		return nil, err
	}
	if offset <= int64(len(data)) {
		data = data[offset:]
	}
	if len(data) > maxOutputs {
		return nil, fmt.Errorf("$HERO_OUTPUT is larger than %d bytes", maxOutputs)
	}
	return parseOutputs(data)
}

// parseOutputs reads $HERO_OUTPUT, which has the format of GitHub
// Actions' $GITHUB_OUTPUT (actions.ParseFile).
func parseOutputs(data []byte) (map[string]string, error) {
	out, err := actions.ParseFile("$HERO_OUTPUT", data, outputName.MatchString)
	if err != nil && strings.Contains(err.Error(), "is not a valid name") {
		err = fmt.Errorf("%w (letters, digits, '_' and '-')", err)
	}
	return out, err
}
