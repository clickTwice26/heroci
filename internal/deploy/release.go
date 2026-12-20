package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// releaseProvider keeps each release in its own directory under
// <to>/releases and makes one live by pointing the <to>/current symlink at
// it. Switching a symlink with rename is atomic: there is never a moment
// without a current release.
type releaseProvider struct {
	to      string   // absolute
	files   []string // relative to the repository
	restart string   // command run after each switch
	keep    int      // releases to keep
	sh      shell
}

func (p *releaseProvider) dir(id string) string {
	return filepath.Join(p.to, "releases", id)
}

// Prepare copies the files into a new release directory. It copies into a
// temporary directory first, so a half-copied release never exists under
// its real name.
func (p *releaseProvider) Prepare(_ context.Context, r Release) (string, error) {
	dir := p.dir(r.ID)
	if _, err := os.Stat(dir); err == nil {
		return dir, nil // prepared before a crash
	}
	tmp := dir + ".partial"
	if err := os.RemoveAll(tmp); err != nil {
		return "", err
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil { //nolint:gosec // the app's own release files
		return "", p.explain(err)
	}
	for _, file := range p.files {
		if err := copyFromRepo(r.Source, file, tmp); err != nil {
			return "", fmt.Errorf("copy %s into the release: %w", file, err)
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}
	return dir, syncDir(filepath.Dir(dir))
}

// explain says what to do when hero serve's sandbox, or the folder's
// owner, keeps heroci from writing there.
func (p *releaseProvider) explain(err error) error {
	if errors.Is(err, syscall.EROFS) || errors.Is(err, fs.ErrPermission) {
		return errcode.Wrap(errcode.AppAccess, err, "heroci may not write to %s; on the server, run: sudo hero app allow <service> --to %s", p.to, p.to)
	}
	return err
}

func (p *releaseProvider) Activate(ctx context.Context, r Release) error {
	return p.switchTo(ctx, r.ID)
}

func (p *releaseProvider) Rollback(ctx context.Context, to Release) error {
	if _, err := os.Stat(p.dir(to.ID)); err != nil {
		return fmt.Errorf("release %s to roll back to is gone: %w", to.ID, err)
	}
	return p.switchTo(ctx, to.ID)
}

// switchTo points current at a release, then runs the restart command.
func (p *releaseProvider) switchTo(ctx context.Context, id string) error {
	current := filepath.Join(p.to, "current")
	tmp := current + ".next"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Relative, so the whole directory can be moved or mounted elsewhere.
	if err := os.Symlink(filepath.Join("releases", id), tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, current); err != nil {
		return fmt.Errorf("switch current to %s: %w", id, err)
	}
	if err := syncDir(p.to); err != nil {
		return err
	}
	if err := p.sh.run(ctx, p.restart, current, "HERO_RELEASE="+id); err != nil {
		return fmt.Errorf("restart: %w", err)
	}
	return nil
}

// Cleanup removes the oldest releases beyond p.keep, and leftover
// half-copied ones, but never one listed in keep.
func (p *releaseProvider) Cleanup(_ context.Context, keep []string) error {
	entries, err := os.ReadDir(filepath.Join(p.to, "releases"))
	if err != nil {
		return err
	}
	var ids []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".partial") {
			_ = os.RemoveAll(filepath.Join(p.to, "releases", e.Name()))
			continue
		}
		ids = append(ids, e.Name())
	}
	slices.Sort(ids) // oldest first: IDs start with the zero-padded deploy number
	for len(ids) > p.keep {
		id := ids[0]
		ids = ids[1:]
		if slices.Contains(keep, id) {
			continue
		}
		if err := os.RemoveAll(p.dir(id)); err != nil {
			return err
		}
	}
	return nil
}

// copyFromRepo copies repo/rel (a file or directory) into dst/rel.
//
// Both sides are opened as os.Root, so no path, even through a symbolic
// link, can read outside the repository or write outside the release: a
// link committed to the repository must not pull server files (say
// /etc/shadow) into a release. Links are copied as links.
func copyFromRepo(repo, rel, dst string) error {
	src, err := os.OpenRoot(repo)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	out, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	return fs.WalkDir(src.FS(), filepath.ToSlash(rel), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			link, err := src.Readlink(path)
			if err != nil {
				return err
			}
			if err := out.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			return out.Symlink(link, path)
		case d.IsDir():
			return out.MkdirAll(path, 0o755)
		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				return err
			}
			return copyFile(src, out, path, info.Mode().Perm())
		default:
			return nil // devices, sockets: not part of a release
		}
	})
}

func copyFile(src, out *os.Root, path string, mode fs.FileMode) error {
	if err := out.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	in, err := src.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	w, err := out.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, in); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Sync(); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

// syncDir makes a rename or new entry in dir durable.
func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // a directory heroci manages
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	if err := d.Close(); syncErr == nil {
		syncErr = err
	}
	return syncErr
}
