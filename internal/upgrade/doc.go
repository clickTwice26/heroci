// Package upgrade replaces the hero binary on a server, and puts the old
// one back if the new one does not come up.
//
// A release is trusted only if its SHA256SUMS file carries a valid
// Ed25519 signature from the release key built into the running hero, and
// the binary's checksum is in that file. Before swapping, the new binary
// must run, and the database is snapshotted. After the swap hero serve is
// restarted and must answer with the new version; if it does not, the
// previous binary (and, if the new one migrated it, the database
// snapshot) is put back and hero serve restarted again. See
// docs/upgrade.md.
package upgrade
