package migrate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// WorkflowsDir is where GitHub reads workflows, relative to the repository.
const WorkflowsDir = ".github/workflows"

// LoadDir reads the workflow files in dir, in name order. With only set,
// it reads just those files (by name, such as ci.yml) and each must exist.
func LoadDir(dir string, only []string) ([]*Workflow, error) {
	names, err := workflowFiles(dir)
	if err != nil {
		return nil, err
	}
	if len(only) > 0 {
		for _, name := range only {
			if !slices.Contains(names, name) {
				return nil, errcode.New(errcode.MigrateInput, "no workflow %s in %s (found: %v)", name, dir, names)
			}
		}
		names = only
	}
	var workflows []*Workflow
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // reading the user's own workflows is the point
		if err != nil {
			return nil, errcode.Wrap(errcode.MigrateInput, err, "read %s", name)
		}
		w, err := Parse(name, data)
		if err != nil {
			return nil, errcode.Wrap(errcode.MigrateInput, err, "read workflow")
		}
		workflows = append(workflows, w)
	}
	return workflows, nil
}

func workflowFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errcode.New(errcode.MigrateInput, "%s not found: run this at the root of a repository that uses GitHub Actions, or pass --dir", dir)
	}
	if err != nil {
		return nil, errcode.Wrap(errcode.MigrateInput, err, "read %s", dir)
	}
	var names []string
	for _, e := range entries {
		if ext := filepath.Ext(e.Name()); !e.IsDir() && (ext == ".yml" || ext == ".yaml") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return nil, errcode.New(errcode.MigrateInput, "no .yml or .yaml files in %s", dir)
	}
	return names, nil
}
