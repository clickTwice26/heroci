// Package inbox stores incoming webhook deliveries on disk before heroci
// answers GitHub, so a crash right after the answer cannot lose a push.
//
// The order is: Save (written and fsynced) → answer 200 → process →
// Done (file removed). If heroci dies anywhere in between, the file is
// still there and Pending returns it on the next start. Processing must
// therefore be idempotent; the store records each delivery ID once.
package inbox

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Delivery is one webhook delivery as received.
type Delivery struct {
	ID         string `json:"id"`    // X-GitHub-Delivery
	Event      string `json:"event"` // X-GitHub-Event
	Body       []byte `json:"body"`
	ReceivedAt int64  `json:"received_at"` // Unix milliseconds
}

// Inbox is a directory of saved deliveries.
type Inbox struct {
	dir string
}

// validID keeps delivery IDs safe to use as file names (no "../").
var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)

// Open returns the inbox in dir, creating the directory if needed.
func Open(dir string) (*Inbox, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create inbox %s: %w", dir, err)
	}
	return &Inbox{dir: dir}, nil
}

// Save durably stores d. Saving the same ID twice keeps the first copy,
// since GitHub may redeliver.
func (in *Inbox) Save(d Delivery) error {
	if !validID.MatchString(d.ID) {
		return fmt.Errorf("invalid delivery id %q", d.ID)
	}
	final := in.path(d.ID)
	if _, err := os.Stat(final); err == nil {
		return nil
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return writeDurably(final, data)
}

// Pending returns every saved delivery not yet marked Done, oldest first.
func (in *Inbox) Pending() ([]Delivery, error) {
	entries, err := os.ReadDir(in.dir)
	if err != nil {
		return nil, err
	}
	var list []Delivery
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue // leftover .tmp files from a crash mid-write are ignored
		}
		data, err := os.ReadFile(filepath.Join(in.dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var d Delivery
		if err := json.Unmarshal(data, &d); err != nil {
			return nil, fmt.Errorf("corrupt inbox file %s: %w", e.Name(), err)
		}
		list = append(list, d)
	}
	slices.SortFunc(list, func(a, b Delivery) int { return cmp.Compare(a.ReceivedAt, b.ReceivedAt) })
	return list, nil
}

// Done removes a processed delivery. Removing one that is gone is fine.
func (in *Inbox) Done(id string) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("invalid delivery id %q", id)
	}
	if err := os.Remove(in.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return syncDir(in.dir)
}

func (in *Inbox) path(id string) string {
	return filepath.Join(in.dir, id+".json")
}

// writeDurably writes data to path so that after it returns, the file is
// complete on disk even if the power fails: write a temporary file, fsync
// it, rename it into place (atomic), then fsync the directory so the
// rename itself is stored.
func writeDurably(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // path is built from a validated delivery ID
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // dir is heroci's own inbox directory
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	if err := d.Close(); err != nil && syncErr == nil {
		return err
	}
	return syncErr
}
