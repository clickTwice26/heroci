// Package server is `hero serve`: the daemon that receives GitHub webhooks,
// queues runs and executes them with a worker pool.
//
// Startup order matters for reliability:
//
//  1. open the database (migrating it, with a backup, if needed),
//  2. recover runs interrupted by a crash,
//  3. process deliveries left in the inbox by a crash,
//  4. start the workers, then the HTTP server, then tell systemd "ready".
//
// Shutdown is the reverse: stop accepting webhooks, stop taking new runs,
// give running runs shutdown_grace to finish, then cancel them (they are
// recorded as interrupted and retried at the next start).
package server
