# Notifications

heroci can tell your team when a build fails, a deploy goes live or is rolled back, or an
approval is waiting: in Slack, in Discord, by email, or through a webhook of your own.

## Set up a channel

1. Get the address messages go to:
   - **Slack:** create an app at api.slack.com/apps, turn on *Incoming Webhooks*, and add one
     for a channel.
   - **Discord:** channel → *Edit channel* → *Integrations* → *Webhooks* → *New webhook*.
2. Put it in a private file on the server. Whoever has this URL can post to your channel, so
   it does not go into `server.yml`, and heroci refuses a file other users can read:

   ```bash
   sudo -u hero sh -c 'umask 077; cat > /etc/hero/slack.url'
   ```

   Paste the URL, press Enter, then Ctrl-D.
3. Add the channel to `server.yml`, under a name of your choice:

   ```yaml
   notify:
     team:
       type: slack            # or discord
       url_file: /etc/hero/slack.url
   ```

4. Check the file, restart, and send a test message:

   ```bash
   sudo -u hero hero serve --check --config /etc/hero/server.yml
   sudo systemctl restart hero
   hero notify test team --server alice@ci.example.com
   ```

## Choose what to hear about

A channel hears about everything unless `events` or `repos` says otherwise:

```yaml
notify:
  team:
    type: slack
    url_file: /etc/hero/slack.url
  production-alerts:
    type: discord
    url_file: /etc/hero/discord.url
    events: [deploy_failed, deploy_rolled_back, approval_waiting]
    repos: [acme/app]
```

| Event | When |
|---|---|
| `run_failed` | A run failed. If its deploy failed, you get the deploy's event instead, not both. |
| `run_recovered` | A run passed after the previous one of the same branch, tag or pull request failed. |
| `deploy_succeeded` | A release is live. |
| `deploy_failed` | A deploy failed. The message says why. |
| `deploy_rolled_back` | The new release went live, failed its check, and the last good one is back. |
| `deploy_skipped` | A deploy did not start: the environment is frozen, automatic deploys are paused after several failures in a row, or a newer run deployed first. |
| `approval_waiting` | A deploy with `approval: required` waits for a person. The message has the command to approve it. |

A run that passes as usual sends nothing. Repositories in shadow mode send nothing.

## Email

```yaml
notify:
  mail:
    type: email
    smtp: smtp.example.com:587
    username: ci@example.com
    password_file: /etc/hero/smtp.password    # chmod 600
    from: ci@example.com
    to: [alice@example.com, bob@example.com]
```

The connection is always encrypted: port 465 uses TLS from the start, any other port must
offer STARTTLS. Only a mail server on the same machine may do without. Leave out `username`
and `password_file` if it needs no login.

## Your own webhook

```yaml
notify:
  pager:
    type: webhook
    url_file: /etc/hero/pager.url
    secret_file: /etc/hero/pager.secret       # optional, at least 16 characters
```

heroci sends a `POST` with this body:

```json
{
  "id": 118,
  "event": "deploy_rolled_back",
  "repo": "acme/app",
  "run": 42,
  "ref": "main",
  "sha": "1f0c9e4d…",
  "env": "production",
  "detail": "health check failed: 502",
  "at": 1782112800000,
  "text": "acme/app: deploy to production was rolled back\n…"
}
```

- Answer with any 2xx status. Redirects are not followed.
- With `secret_file`, the header `X-Hero-Signature-256` is `sha256=` and the HMAC-SHA256 of
  the body in hex, as in GitHub's webhooks. Check it before you trust the message.
- After a crash the same event can arrive twice, with the same `id`.

## When a message does not arrive

A message is stored together with the change it tells about, and sent in the background.
A chat service that is down never slows a build or a deploy. heroci tries again after a few
seconds, then less and less often, for a day. So if a URL or password was wrong, fix it and
restart, and the day's messages still arrive.

```bash
hero notify --server alice@ci.example.com     # each channel: last sent, waiting, last error
hero doctor --server alice@ci.example.com     # warns about a channel that fails
```

A channel you add starts with what happens from then on, not with old events.
