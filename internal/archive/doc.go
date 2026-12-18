// Package archive packs files of a workspace into a .tar.gz and unpacks
// them again, for the cache and artifacts.
//
// Unpacking never writes outside the target directory: entries with
// absolute paths or ".." are refused, and so is writing through a
// symbolic link, including one that was already in the directory (a
// repository can commit `node_modules -> /etc`). Packed symbolic links
// are kept only when they point inside the archive's root.
package archive
