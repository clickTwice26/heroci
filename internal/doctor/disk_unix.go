//go:build unix

package doctor

import (
	"fmt"
	"syscall"
)

// Disk checks free space where heroci keeps its data: a full disk stops
// builds and, worse, database writes.
func Disk(path string) Check {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Warnf("disk", "", "cannot read free space of %s: %v", path, err)
	}
	// The field types differ between systems (int64 on FreeBSD); all are
	// counts, so never negative.
	bsize := uint64(st.Bsize)                                       //nolint:gosec,unconvert,nolintlint // see above
	free, total := uint64(st.Bavail)*bsize, uint64(st.Blocks)*bsize //nolint:gosec,unconvert,nolintlint // see above
	detail := fmt.Sprintf("%s free of %s on %s", bytesText(free), bytesText(total), path)
	if free < 1<<30 || free*20 < total { // under 1 GiB or 5%
		return Warnf("disk", "free space: old logs are in <data_dir>/logs, old snapshots in <data_dir>/backups", "%s", detail)
	}
	return Okf("disk", "%s", detail)
}

func bytesText(n uint64) string {
	const unit = 1 << 10
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
