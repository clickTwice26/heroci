# Running the heroci server

`hero serve` receives GitHub webhooks, queues a run for each push, and runs the pipeline
from that commit's `hero.yml` on the server. This page sets it up by hand; `hero connect`
(milestone M7) will do the same steps for you.

> Status: milestone M3. Results are not reported back to GitHub yet (M5), and private
> repositories need a clone URL the server can already read (for example a deploy key in
> `~hero/.ssh`). To watch and control runs from your computer, see [cli.md](cli.md).

## 1. Install

```bash
sudo install -m 0755 bin/hero /usr/local/bin/hero
sudo useradd --system --home /var/lib/hero --shell /usr/sbin/nologin hero
sudo install -d -o hero -g hero -m 0750 /etc/hero /var/lib/hero
```

## 2. Create a webhook secret

```bash
openssl rand -hex 32 | sudo -u hero tee /etc/hero/acme-app.secret >/dev/null
sudo chmod 600 /etc/hero/acme-app.secret
```

heroci refuses secret files other users can read, and secrets shorter than 16 characters.

## 3. Write `/etc/hero/server.yml`

```yaml
version: 1
listen: 127.0.0.1:8080      # put Caddy or Nginx with TLS in front of this
data_dir: /var/lib/hero
workers: 2                  # runs at the same time
max_attempts: 2             # tries for a run interrupted by a crash
shutdown_grace: 5m          # time running runs get to finish on stop
reconcile_every: 5m         # how often to look for pushes whose webhook never arrived

repos:
  acme/app:
    clone_url: https://github.com/acme/app.git
    webhook_secret_file: /etc/hero/acme-app.secret
```

Unknown keys are errors. Check the file without starting anything:

```bash
sudo -u hero hero serve --check --config /etc/hero/server.yml
```

## 4. Start it with systemd

```bash
sudo cp contrib/systemd/hero.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now hero
journalctl -u hero -f
```

The unit restarts heroci if it exits or stops answering its watchdog, kills any build left
running if heroci dies, and only lets heroci write to `/var/lib/hero`.

## 5. Add the webhook on GitHub

Repository → **Settings → Webhooks → Add webhook**:

| Field | Value |
|---|---|
| Payload URL | `https://ci.example.com/webhook/github` |
| Content type | `application/json` |
| Secret | the content of `/etc/hero/acme-app.secret` |
| Events | *Pushes* and *Pull requests* |

GitHub sends a `ping` first; heroci answers `pong` if the secret matches.

## 6. Add `on.push` to `hero.yml`

A push only starts a run when the commit's `hero.yml` asks for it:

```yaml
on:
  push: { branches: [main, "release/*"] }
```

Other pushes are recorded as **skipped**, with the reason.

To show runs as checks on GitHub, build pull requests and serve a badge, see
[github.md](github.md).

## What happens to a push

1. The webhook's signature is checked against each configured repository's secret **before**
   the body is read; a secret only vouches for its own repository.
2. The delivery is written to `data_dir/inbox/` and fsynced, then GitHub gets `202 Accepted`.
3. The delivery is recorded in the database together with its run, in one transaction, so a
   redelivery never builds twice.
4. A worker fetches the repository into its mirror (`data_dir/repos/`), checks the commit out
   into `data_dir/work/<run>/`, runs the pipeline and writes the log to
   `data_dir/logs/<run>/attempt-<n>.log`.

Builds get a minimal environment (`PATH`, `HOME`, `USER`, `LANG`, `LC_ALL`, `TMPDIR`, `TZ`),
never the daemon's own.

## When things go wrong

| Event | What heroci does |
|---|---|
| heroci crashes or is killed mid-run | On start, the run is marked *interrupted*, then queued again — or *failed* after `max_attempts`. |
| Crash right after GitHub got `202` | The delivery is still in the inbox and is processed on start. |
| GitHub redelivers a webhook | Recognised by its delivery ID; nothing runs twice. |
| A webhook never arrives | The reconciliation loop finds the new commit within `reconcile_every`. |
| GitHub's API is down | Check updates wait in the outbox and are retried for a day; runs carry on. |
| `systemctl stop hero` | No new webhooks or runs; running runs get `shutdown_grace`, then are interrupted and retried at the next start. |
| A database upgrade on a new version | The database is copied to `hero.db.backup-v<N>-<time>` first. |
| heroci hangs | The watchdog stops being fed and systemd restarts it. |

## Endpoints

| Path | Purpose |
|---|---|
| `POST /webhook/github` | GitHub webhooks |
| `GET /healthz` | `200 ok` when the database answers |
| `GET /badge/<owner>/<name>.svg` | status badge, for repositories with `badge: true` |

The CLI does not use HTTP: it reaches the daemon over SSH through the unix socket
`data_dir/hero.sock` (owner and `hero` group only). See [cli.md](cli.md).

## Data directory

```
/var/lib/hero/
  hero.db            state (SQLite, WAL)
  hero.sock          control socket for the CLI (through `hero rpc`)
  inbox/             deliveries not yet processed
  repos/<owner>/<repo>.git   bare mirrors
  work/<run>/        worktree of a running run
  logs/<run>/attempt-<n>.log
```
