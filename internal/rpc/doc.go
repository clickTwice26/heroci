// Package rpc is the protocol between the hero CLI and hero serve.
//
// The CLI runs `ssh <server> hero rpc`, which connects to the daemon's
// unix socket, so the conversation travels over SSH and needs no open port.
// Messages are JSON, one per line, and carry the protocol version:
//
//	→ {"v":1,"id":1,"method":"runs.get","params":{"id":42}}
//	← {"v":1,"id":1,"result":{"id":42,"state":"running",...}}
//
// A request gets exactly one final reply: "result" or "error". Before it,
// a streaming request (such as following a log) may get any number of
// "event" replies. Requests are handled one at a time, in order.
//
// Errors carry a stable code from package errcode, so the CLI shows the
// same codes and help as for local errors.
package rpc
