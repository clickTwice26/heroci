package deploy

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Providers that cannot roll back from what is live (compose,
// kubernetes) keep what each release needs in <state>/<release>/.

// saveRelease writes a release's folder once, all or nothing: fill gets a
// temporary folder that is renamed into place when it returns nil.
func saveRelease(state, id string, fill func(tmp string) error) error {
	if state == "" {
		return errors.New("this provider needs the server's state folder")
	}
	dir := filepath.Join(state, id)
	if _, err := os.Stat(dir); err == nil {
		return nil // saved before a crash
	}
	tmp := dir + ".partial"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := fill(tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

// savedDir is a saved release's folder, or an error if it is gone.
func savedDir(state, id string) (string, error) {
	dir := filepath.Join(state, id)
	if _, err := os.Stat(dir); err != nil {
		return "", errors.New("what release " + id + " needs to come back is gone: " + err.Error())
	}
	return dir, nil
}

// cleanupSaved removes saved releases beyond the newest n, never those
// in keep.
func cleanupSaved(state string, n int, keep []string) error {
	entries, err := os.ReadDir(state)
	if err != nil {
		return err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasSuffix(e.Name(), ".partial") {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	for i, id := range ids {
		if i >= n && !slices.Contains(keep, id) {
			if err := os.RemoveAll(filepath.Join(state, id)); err != nil {
				return err
			}
		}
	}
	return nil
}
