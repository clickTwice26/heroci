# Reliability checklist

heroci deploys to production. A crash, a full disk or a lost network connection must never
leave an app half-deployed or lose a push. Any pull request that touches **persisted state,
processes, deploys or the network** must answer every question below in its description.

## The questions

1. **What if the process is killed (`kill -9`) at each line that changes state?**
   On restart, does recovery bring the system to a correct state? Which state?
2. **Is every state change written to disk *before* the action it describes?**
   (Write intent → act → record result.)
3. **Is the action idempotent?** If recovery runs it twice, is the result the same?
4. **Does every blocking call have a timeout or a cancellable context?**
5. **What happens when the disk is full?** Do we fail cleanly with a clear error code?
6. **What happens when the network is down or slow?** Retry with backoff, or fail cleanly?
7. **Are child processes cleaned up?** (Whole process group, on timeout and on cancel.)
8. **Can this leave the last known-good release unusable?** It must not.
9. **Is the failure visible?** Logged, recorded in state, reported to the user with an error code.
10. **Is there a test that proves the answers above?** (Unit, integration or fault-injection.)

## Patterns we use

| Need | Pattern |
|---|---|
| Change state | One `state.Transition` call in one SQLite transaction (from M2). |
| Multi-step action (deploy) | Append-only journal; each step idempotent; recovery replays it. |
| External notifications (GitHub status) | Outbox table, delivered with retries; never blocks the main flow. |
| Incoming events (webhooks) | Write to inbox + fsync, then acknowledge, then process idempotently. |
| Running commands | Own process group; SIGTERM, grace period, then SIGKILL the whole group. |

## Fail safe, not fail open

When heroci is unsure, it **stops and keeps the last good state running**, and tells the user.
It never guesses forward in production.
