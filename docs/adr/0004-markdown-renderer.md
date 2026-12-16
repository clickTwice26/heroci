# 0004. Use goldmark to show the docs as HTML

- **Status:** accepted
- **Date:** 2026-12-16

## Context

`hero docs` shows the Markdown in `docs/` as web pages. The pages use headings, tables, code
blocks, lists and links. Turning Markdown into HTML correctly is subtle (CommonMark has
hundreds of rules), and doing it wrong is a security risk: the HTML must never carry
scripts, even from a malicious page in a fork.

## Decision

Use `github.com/yuin/goldmark` with its GitHub-flavoured Markdown extension. Raw HTML in
Markdown is dropped and `javascript:` links are refused (goldmark's safe default, which we
never change). heroci adds its own heading IDs and rewrites links between pages.

## Consequences

- One pure-Go dependency with no dependencies of its own; CommonMark compliant.
- Only `hero docs` uses it; the daemon never renders Markdown.

## Alternatives considered

- **Our own renderer:** small for the subset we use today, but every new page would risk
  hitting an unsupported rule, and escaping bugs would be ours.
- **Rendering in the browser with JavaScript:** needs a JS library too, and the docs would
  not work for text-only clients.
- **Serving Markdown only:** fine for agents (we do that too), poor for people.
