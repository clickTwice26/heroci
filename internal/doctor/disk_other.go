//go:build !unix

package doctor

// Disk is not checked on this system.
func Disk(path string) Check {
	return Okf("disk", "not checked on this system")
}
