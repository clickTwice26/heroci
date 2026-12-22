// Package dashboard shows runs, logs, deploys and environments in a
// browser. `hero docs --dashboard` serves it on 127.0.0.1 of the user's own
// computer and reads from the server over the CLI's connection (SSH), so
// the server exposes nothing new and access is the user's SSH access.
//
// It only reads: no page or request changes anything on the server.
// Pages are plain HTML; a small script refreshes them and follows logs.
package dashboard
