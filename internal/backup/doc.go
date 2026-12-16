// Package backup writes and restores heroci's state: one .tar.gz with
// the database, server.yml and, if asked, the key files.
//
// A backup is taken while hero serve runs, from a read-only snapshot of
// the database. Restore checks everything in the archive (checksums,
// SQLite integrity, schema version) before it changes anything, never
// deletes the database it replaces, and refuses to run while hero serve
// does. See docs/backup.md.
package backup
