package archive

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Pack writes the files and directories named by paths (relative to
// root, slash-separated) into w as a gzipped tar. Paths that do not exist
// are skipped and returned, so callers can say which were missing.
func Pack(w io.Writer, root string, paths []string) (missing []string, err error) {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, p := range paths {
		clean, err := safeRel(p)
		if err != nil {
			return nil, err
		}
		start := filepath.Join(root, filepath.FromSlash(clean))
		if _, err := os.Lstat(start); errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, p)
			continue
		}
		if err := filepath.WalkDir(start, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return addEntry(tw, root, file, d)
		}); err != nil {
			return nil, fmt.Errorf("pack %s: %w", p, err)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return missing, gz.Close()
}

func addEntry(tw *tar.Writer, root, file string, d fs.DirEntry) error {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return err
	}
	info, err := d.Info()
	if err != nil {
		return err
	}
	link := ""
	if info.Mode()&fs.ModeSymlink != 0 {
		if link, err = os.Readlink(file); err != nil {
			return err
		}
		if !linkInside(filepath.ToSlash(rel), filepath.ToSlash(link)) {
			return nil // a link out of the workspace is not worth keeping, nor safe
		}
	} else if !info.Mode().IsRegular() && !info.IsDir() {
		return nil // devices, sockets, pipes
	}
	hdr, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	hdr.Name = filepath.ToSlash(rel)
	hdr.Uname, hdr.Gname = "", ""
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(file) //nolint:gosec // a file of the workspace being packed
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(tw, f)
	return err
}

// Unpack extracts a gzipped tar made by Pack into root. Existing files are
// replaced. See the package doc for what it refuses.
func Unpack(r io.Reader, root string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("unpack: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("unpack: %w", err)
		}
		if err := extract(tr, hdr, root); err != nil {
			return fmt.Errorf("unpack %s: %w", hdr.Name, err)
		}
	}
}

func extract(tr *tar.Reader, hdr *tar.Header, root string) error {
	rel, err := safeRel(hdr.Name)
	if err != nil {
		return err
	}
	if err := noLinksOnTheWay(root, rel); err != nil {
		return err
	}
	target := filepath.Join(root, filepath.FromSlash(rel))
	mode := fs.FileMode(hdr.Mode & 0o755) // never group/world-writable, never setuid
	switch hdr.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(target, mode|0o700)
	case tar.TypeReg:
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		_ = os.Remove(target)                                                  // replace, never write through what was there
		f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) //nolint:gosec // path checked by safeRel and noLinksOnTheWay
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, tr); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	case tar.TypeSymlink:
		if !linkInside(rel, hdr.Linkname) {
			return fmt.Errorf("link to %q leaves the directory", hdr.Linkname)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		_ = os.Remove(target)
		return os.Symlink(hdr.Linkname, target)
	default:
		return nil // nothing else is ever packed
	}
}

// safeRel cleans a relative, slash-separated path and refuses one that is
// absolute, empty or climbs out with "..".
func safeRel(p string) (string, error) {
	clean := path.Clean(strings.ReplaceAll(p, "\\", "/"))
	if clean == "." || path.IsAbs(clean) || filepath.IsAbs(p) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("path %q must stay inside the directory", p)
	}
	return clean, nil
}

// linkInside reports whether a symlink at rel pointing to target stays
// inside the root.
func linkInside(rel, target string) bool {
	if path.IsAbs(target) || filepath.IsAbs(target) {
		return false
	}
	_, err := safeRel(path.Join(path.Dir(rel), target))
	return err == nil
}

// noLinksOnTheWay refuses rel if any directory between root and it is a
// symbolic link, so nothing is written through one.
func noLinksOnTheWay(root, rel string) error {
	parts := strings.Split(rel, "/")
	dir := root
	for _, part := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // the rest will be created as real directories
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; refusing to write through it", part)
		}
	}
	return nil
}
