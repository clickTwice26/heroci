// Package github talks GitHub's webhook protocol: it checks that a
// delivery really comes from GitHub and reads the events heroci acts on.
//
// Security rule: VerifySignature must succeed before a body is parsed.
// The check uses a constant-time comparison so the secret cannot be guessed
// byte by byte from response times.
package github
