# 0001. Use gopkg.in/yaml.v3 to read hero.yml

- **Status:** accepted
- **Date:** 2026-12-16

## Context

`hero.yml` is YAML, because most users arrive from GitHub Actions. The Go standard library has
no YAML parser. Good error messages need the **line number** of every key, so users (and AI
agents) can find mistakes quickly.

## Decision

Use `gopkg.in/yaml.v3`. We decode into typed structs with unknown fields rejected, and also
keep the parsed `yaml.Node` tree to look up line numbers for validation errors.

## Consequences

- One small, widely used dependency with no further dependencies of its own.
- Typos in keys are caught (`KnownFields`), with line numbers.
- The module is in maintenance mode; if it is ever abandoned for security fixes, the
  community fork `go.yaml.in/yaml/v3` is API-compatible and a drop-in replacement.

## Alternatives considered

- **Writing our own YAML parser:** YAML is large and subtle; a bug would be a security risk.
- **TOML or JSON for the pipeline file:** easier to parse, but unfamiliar to GitHub Actions users.
- **sigs.k8s.io/yaml:** converts to JSON first and loses line numbers.
