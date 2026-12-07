---
description: Work this repo's Morana Manifold task queue (add, list, next, done)
argument-hint: add "<title>" | list [--status open] | next | done <id> --proof "<proof>"
allowed-tools: Bash(${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh queue:*)
---

Run `${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh queue $ARGUMENTS` from the repo root and summarise the result.

- With no arguments, run `queue list --status open`.
- `next` claims the oldest open item: start working on it straight away.
- `done` needs real proof (a landed sha, test output or a URL); never close an item without it.
