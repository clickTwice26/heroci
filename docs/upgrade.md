# Upgrades

```bash
sudo hero upgrade                    # the latest release
sudo hero upgrade --version v0.2.0   # a given release
sudo hero upgrade --rollback         # put the previous binary back
```

Run it on the server. Then upgrade `hero` on your computer to the same version; `hero doctor
--server …` warns when the two differ.

## What happens

1. **Download and check.** hero downloads this platform's binary, `SHA256SUMS` and
   `SHA256SUMS.sig` from the GitHub release. The checksums file must carry a valid Ed25519
   signature from the release key **built into the hero that is running**, and list the binary
   with a matching SHA-256. Anything else is refused: a compromised download server cannot
   push a binary.
2. **Try it.** The new binary must run (`hero version`) before anything changes.
3. **Snapshot.** The database is copied to `data_dir/backups/hero-pre-upgrade-<time>.db`.
4. **Swap.** The installed binary is kept as `/usr/local/bin/hero.previous`, and the new one is
   moved into place atomically: the file is always the whole old or the whole new binary.
5. **Restart and wait.** `hero serve` is restarted; within a minute it must answer on its
   control socket as the new version.
6. **Roll back if not.** The previous binary goes back and `hero serve` is restarted. If the new
   version had already migrated the database, the snapshot goes back too (the migrated database
   is kept as `hero.db.failed-upgrade-<time>`); what ran in between is lost. The error says
   which step failed; `journalctl -u hero` says why the new version did not start.

Running runs are interrupted by the restart and retried (see `max_attempts` in
[server.md](server.md)). Upgrade when the server is quiet, or `hero freeze` deploys first.

`--binary FILE` installs a binary you built or copied yourself, with every step above except
the signature check: you vouch for it.

## Versions and migrations

heroci follows [semantic versioning](https://semver.org): a minor release never breaks
`hero.yml`, `server.yml` or the CLI, and anything removed is first deprecated for at least two
minor releases, with warnings in the CLI, the logs and `hero doctor`. (Before 1.0, the release
notes say so explicitly whenever a 0.x release has to break something.)

Database migrations only move forward, in order, so any newer hero can upgrade any older
database in one step. Before migrating, hero copies the database to
`hero.db.backup-v<N>-<time>`; and every hero refuses a database newer than it knows, which is
why a rollback across a migration puts the snapshot back.

## Release signing (maintainers)

The release key is an Ed25519 key pair. Create it once, offline:

```bash
openssl genpkey -algorithm ed25519 -out release-signing.pem
openssl pkey -in release-signing.pem -pubout -outform DER | tail -c 32 | base64 -w0
```

Put the private key (the PEM) in the repository secret `RELEASE_SIGNING_KEY` and the base64
public key in the repository variable `RELEASE_PUBLIC_KEY`. Pushing a `v*` tag runs
`.github/workflows/release.yml`: it tests, builds for Linux and macOS (amd64 and arm64) with the public key built in
(`-X main.releaseKey=…`), signs `SHA256SUMS`, checks the signature with hero's own verifier,
and publishes the release. A hero built without a key (`make build`) refuses downloads and
upgrades only with `--binary`.

Changing the key means every installed hero must be upgraded once with `--binary` to a build
that knows the new key.
