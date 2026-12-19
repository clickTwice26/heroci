package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/migrate"
)

// migrateOutput is `hero migrate --json`.
type migrateOutput struct {
	Out    string          `json:"out"` // the file written, or "-"
	YAML   string          `json:"yaml"`
	Report *migrate.Report `json:"report"`
}

// runMigrate converts another CI system's pipelines into hero.yml. Only
// GitHub Actions is supported; the source is an argument so others can
// follow without a new command.
func runMigrate(_ context.Context, app *App, args []string) error {
	fs := app.newFlags("migrate")
	dir := fs.String("dir", migrate.WorkflowsDir, "folder of the workflow files")
	var only listFlag
	fs.Var(&only, "workflow", "convert only this workflow file, e.g. ci.yml (repeatable)")
	out := fs.String("out", config.FileName, `file to write, or "-" for stdout`)
	force := fs.Bool("force", false, "overwrite the file if it exists")
	asJSON := fs.Bool("json", false, "print the result and the report as JSON")
	args, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(args) != 1 || args[0] != "github-actions" {
		return errcode.New(errcode.Usage, "usage: hero migrate github-actions [--dir DIR] [--workflow FILE] [--out FILE] [--force] [--json]")
	}

	workflows, err := migrate.LoadDir(app.path(*dir), only)
	if err != nil {
		return err
	}
	res, err := migrate.Convert(workflows)
	if err != nil {
		return err
	}
	if *out != "-" {
		if err := app.writeNew(*out, res.YAML, *force); err != nil {
			return err
		}
	}
	if *asJSON {
		return writeJSON(app, migrateOutput{Out: *out, YAML: string(res.YAML), Report: &res.Report})
	}
	report := app.Stdout
	if *out == "-" {
		if _, err := app.Stdout.Write(res.YAML); err != nil {
			return err
		}
		report = app.Stderr
	}
	return printMigrateReport(report, res, *out, len(workflows))
}

func printMigrateReport(w io.Writer, res *migrate.Result, out string, workflows int) error {
	if err := res.Report.WriteText(w); err != nil {
		return err
	}
	written := "converted"
	if out != "-" {
		written = "wrote " + out + " from"
	}
	_, err := fmt.Fprintf(w, "%s %d workflow(s): %d converted, %d mapped, %d need your attention.\n"+
		"Check it with `hero validate` and `hero plan`, then try it next to GitHub Actions (see `hero docs migrate`).\n",
		written, workflows, res.Report.Count(migrate.Converted), res.Report.Count(migrate.Mapped), res.Report.Count(migrate.Manual))
	return err
}

// path resolves p against the working directory.
func (a *App) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(a.Dir, p)
}

// writeNew writes a file, relative to the working directory, that must
// not exist yet unless force is set.
func (a *App) writeNew(name string, data []byte, force bool) error {
	path := a.path(name)
	if _, err := os.Stat(path); err == nil && !force {
		return errcode.New(errcode.MigrateOutput, "%s already exists", name)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("check %s: %w", name, err)
	}
	// hero.yml belongs in the repository, readable like any source file.
	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // see above
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}
