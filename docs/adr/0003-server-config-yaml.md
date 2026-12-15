# 0003. Server configuration is YAML, not TOML

- **Status:** accepted
- **Date:** 2026-12-16

## Context

PLAN.md first named the server config `/etc/hero/hero.toml`. Reading TOML needs another
third-party module; the project already depends on `gopkg.in/yaml.v3` for `hero.yml`
(ADR 0001) and has line-numbered error reporting built on it.

## Decision

The server config is `/etc/hero/server.yml`, read with the same strict decoding (unknown keys are
errors) as `hero.yml`.

## Consequences

- No new dependency; one config language for users to learn.
- PLAN.md is updated to say `server.yml`.

## Alternatives considered

- **TOML:** slightly nicer for flat settings, but an extra dependency for little gain.
- **JSON:** no comments, poor for hand-edited config.
