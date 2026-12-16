# Backups and health checks

heroci keeps its state in one SQLite database, `data_dir/hero.db`: runs, deploys, environments
and the encrypted secrets. This page covers copying it somewhere safe, getting it back, and
checking that a server is healthy.

## Automatic snapshots

`hero serve` copies the database once a day to `data_dir/backups/hero-auto-<time>.db`, and
keeps the last seven. They protect against a bad upgrade or a mistake, **not** against losing
the disk: copy backups off the machine too.

## `hero backup`

Run it on the server. `hero serve` can keep running: the database is copied from a consistent,
read-only snapshot.

```bash
sudo -u hero hero backup                          # → /var/lib/hero/backups/hero-<time>.tar.gz
sudo hero backup --out /mnt/offsite/hero.tar.gz   # anywhere else
sudo hero backup --include-keys --out hero-full.tar.gz
```

A backup is one `.tar.gz` holding:

| File | What |
|---|---|
| `manifest.json` | hero version, database schema, and a SHA-256 checksum of every file |
| `hero.db` | the database |
| `server.yml` | the configuration |
| `keys/…` | only with `--include-keys`: the secrets key, webhook secrets and GitHub key or token |

Without `--include-keys` a backup holds no key, so it is safe to store like any other file:
the secrets in it are encrypted. Keep the keys apart (a password manager is fine). A backup
*with* keys must be kept as safe as the keys themselves. A backup is written under a temporary
name and renamed when complete, so a file named `hero-*.tar.gz` is never half-written.

## `hero restore`

```bash
sudo systemctl stop hero
sudo hero restore hero-20261216T030000Z.tar.gz
sudo hero doctor
sudo systemctl start hero
```

Restore checks everything **before** it changes anything: every checksum, SQLite's integrity
check, and that the schema is one this hero can open. A damaged or incomplete archive is never
restored. Then:

- The current database is moved to `hero.db.before-restore-<time>`, never deleted.
- `server.yml` and key files are written only where nothing exists yet. An existing file that
  differs is kept, and the backup's copy is put next to it as `<file>.from-backup` for you to
  compare.
- Key files are written only to paths that `server.yml` names.
- Restore refuses to run while `hero serve` runs on the same data.

**On a new server**, install heroci (`hero connect`, or [server.md](server.md)), stop it, and
restore a backup made with `--include-keys` (or copy the keys back by hand first). Restore
reads the data directory from the backup's `server.yml` when there is none yet.

An automatic snapshot (`hero-auto-*.db`) is a plain database file: to use one, stop
`hero serve` and copy it over `hero.db` (removing `hero.db-wal` and `hero.db-shm`).

## `hero doctor`

```bash
sudo hero doctor                     # on the server: checks its files
hero doctor --server alice@ci        # from your computer: the connection, then the server
hero doctor                          # in a project, without a server: git and hero.yml
```

Each line is `✓` (fine), `!` (works, but needs attention) or `✗` (broken), and every problem
says what to do. On the server it checks `server.yml`, whether `hero serve` runs, the database's
integrity and schema, the secrets key and its permissions, free disk space, git, how old the
newest backup is, and the GitHub setup. From your computer it also checks that SSH works and
that both sides run the same hero version. It exits with status 1 if any check fails, so it
fits in a monitoring script. AI agents get the same checks through the MCP tool `server_doctor`.

## `hero support-bundle`

When you ask for help, attach a support bundle:

```bash
sudo hero support-bundle             # → hero-support-<time>.tar.gz
```

It holds the hero version and system, the doctor checks, `server.yml` (which names key files
but holds no key), a listing of the data directory (names and sizes, not contents), the last
50 runs, and the end of `hero serve`'s journal. Before writing it, hero reads every secret value
the server has (stored secrets, webhook secrets, GitHub credentials) and masks each of them as
`***` in every file. It is plain text: unpack it and read it before you share it.
