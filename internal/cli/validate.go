package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/clickTwice26/heroci/internal/config"
)

// fileFlag adds the --file flag shared by commands that read hero.yml.
func fileFlag(fs *flag.FlagSet) *string {
	return fs.String("file", config.FileName, "path to the pipeline file")
}

// loadConfig reads the pipeline file, relative to the working directory.
func (a *App) loadConfig(file string) (*config.File, error) {
	if !filepath.IsAbs(file) {
		file = filepath.Join(a.Dir, file)
	}
	return config.Load(file)
}

type validateOutput struct {
	Valid    bool             `json:"valid"`
	Jobs     []string         `json:"jobs,omitempty"`
	Problems []config.Problem `json:"problems,omitempty"`
	Error    string           `json:"error,omitempty"`
}

func runValidate(_ context.Context, app *App, args []string) error {
	fs := app.newFlags("validate")
	file := fileFlag(fs)
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	f, err := app.loadConfig(*file)
	if *asJSON {
		_ = writeJSON(app, newValidateOutput(f, err))
		return err
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(app.Stdout, "%s is valid: %d job(s): %v\n", *file, len(f.Jobs), config.JobNames(f))
	return nil
}

func newValidateOutput(f *config.File, err error) validateOutput {
	if err == nil {
		return validateOutput{Valid: true, Jobs: config.JobNames(f)}
	}
	out := validateOutput{Error: err.Error()}
	var invalid *config.InvalidError
	if errors.As(err, &invalid) {
		out.Problems = invalid.Problems
	}
	return out
}
