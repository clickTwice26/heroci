# 0006. Seal secrets with AES-256-GCM from the standard library

- **Status:** accepted
- **Date:** 2026-12-16

## Context

`hero serve` stores the secrets builds and deploys need (database URLs, API keys). A copy of
the database (a backup, a stolen disk) must not reveal them. PLAN.md first named
XChaCha20-Poly1305, which needs `golang.org/x/crypto`.

## Decision

Use AES-256-GCM from `crypto/aes` and `crypto/cipher`, with a random 96-bit nonce per value
and the repository and secret name as additional data.

- The key is 32 random bytes, base64 in a file with mode 0600 (`hero keygen`), outside the
  database and outside the data directory, or a systemd credential.
- Binding values to `repo` + `name` means a sealed value copied into another slot does not open.

## Consequences

- No new dependency; the standard library's AES-GCM is constant-time with AES-NI/ARMv8 and is
  FIPS-validated in Go's FIPS mode.
- Random 96-bit nonces are safe up to about 2³² values per key. A server stores hundreds of
  secrets and re-seals them only when they change, so this limit is far away.
- Rotating the key means re-sealing every value; `hero secrets rotate-key` can come later.

## Alternatives considered

- **XChaCha20-Poly1305 (`x/crypto`):** 192-bit nonces remove the nonce-count limit, which this
  volume never approaches. Not worth a dependency.
- **age / NaCl box:** public-key encryption would let the CLI encrypt without the server key,
  but the value travels over SSH to the server anyway.
