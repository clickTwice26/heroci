// Package store keeps heroci's server state in one SQLite file.
//
// The database is opened for durability (WAL journal, synchronous=FULL), so
// a committed change survives a crash or power loss. Schema changes are the
// numbered .sql files in migrations/, applied in order, each in its own
// transaction. Before an existing database is migrated, a full copy is
// written next to it, so an upgrade can always be undone.
//
// All SQL lives in this package. Other packages call typed methods.
// See docs/adr/0002-sqlite-store.md for why SQLite.
package store
