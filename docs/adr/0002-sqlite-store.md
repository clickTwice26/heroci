# 0002. Keep server state in SQLite (modernc.org/sqlite)

- **Status:** accepted
- **Date:** 2026-12-16

## Context

`hero serve` must survive crashes, `kill -9` and power loss without losing a push or a run's
state. It must stay one static binary with no database server to install.

## Decision

Store state in one SQLite file using the pure-Go driver `modernc.org/sqlite` (no CGO), opened with:

- `journal_mode=WAL` — readers never block the writer; crash-safe.
- `synchronous=FULL` — a committed transaction is on disk before the call returns.
- `foreign_keys=ON`, `busy_timeout=5000`.
- One open connection. heroci writes little; one connection removes every "database is locked"
  race and keeps the code simple.

Schema changes are numbered `.sql` files embedded in the binary, applied in order, each in its own
transaction, forward-only. Before migrating an existing database, a full copy is written with
`VACUUM INTO`, so a failed upgrade can always be undone.

## Consequences

- Static binary stays static; `CGO_ENABLED=0` builds keep working.
- The driver is large (it is SQLite translated to Go), which adds several MB to the binary.
- One connection limits write throughput; fine for a CI server, revisit if measurements say so.

## Alternatives considered

- **mattn/go-sqlite3:** needs CGO, breaks static cross-compilation.
- **bbolt / plain files:** no transactions across tables, no SQL for queries and audits.
- **PostgreSQL:** another server to install, back up and secure — against the "one binary" principle.
