//go:build !unix

package backup

// MatchOwner does nothing on this system.
func MatchOwner(string, string) {}
