# Dashboard

See runs, live logs, deploys and environments in your browser:

```bash
hero docs --dashboard --server alice@ci.example.com     # or set HERO_SERVER
```

It opens a page on your own computer. The command keeps running; stop it with Ctrl-C.

- **First page:** deploys waiting for approval, what is live in each environment, the newest
  runs and the newest deploys. Click a repository's name to see only its runs and deploys.
- **A run's page:** commit, state, why it failed, who approved its deploys, its history, and its
  log, which follows a running build.

Pages refresh by themselves. "Not updating" at the top means the server cannot be reached;
the page goes on by itself when it can.

## It is read-only, and private

- Nothing on the dashboard changes anything. To act, use the CLI: `hero approve`, `hero
  rerun`, `hero cancel`, `hero freeze`. The pages show the command where one is needed.
- The server opens no new port. The page talks to `hero docs` on your computer
  (`127.0.0.1`), which reaches the server over your SSH connection. Whoever can use the CLI
  can use the dashboard, and nobody else.
- The address contains a key made for this one start, so other people with an account on your
  computer cannot read your logs. Without it, the dashboard refuses to answer. Open the
  address the command prints rather than a bookmark.

To hear about failures without looking, see [notifications.md](notifications.md).
