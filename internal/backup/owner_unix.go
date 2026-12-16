//go:build unix

package backup

import (
	"os"
	"syscall"
)

// matchOwner gives path the owner of dir, when run as root: restore runs
// with sudo, but hero serve must be able to write the database.
func matchOwner(path, dir string) {
	info, err := os.Stat(dir)
	if err != nil || os.Geteuid() != 0 {
		return
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(path, int(st.Uid), int(st.Gid))
	}
}
