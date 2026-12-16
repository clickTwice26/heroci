// Package secrets encrypts the secrets builds and deploys need, and masks
// their values in logs.
//
// Secrets are sealed with AES-256-GCM (ADR 0006). The key is 32 random
// bytes in a file readable only by hero, never in the database: a copy of
// the database alone reveals nothing. Each value is bound to its
// repository and name, so a sealed value moved to another slot does not
// open.
package secrets
