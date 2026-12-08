# Morana Manifold (Claude Code plugin)

Guard, research, a per-repo task queue and a one-commit land flow for Claude Code, by Rift Root LLC.

## Install

1. Put the `morana` command on PATH (or set `MORANA_BIN`): `go install github.com/riftroot/morana-manifold/cli/cmd/morana@latest`. Without it the guard refuses every command and says why.
2. In Claude Code: `/plugin marketplace add riftroot/morana-manifold`, then `/plugin install morana-manifold@morana-manifold`.
3. Guard Local works now, with no account and no network. For the rest run `morana login` (opens https://moranamanifold.com/device) or `morana licence install <file>`.

`morana status` shows what is active. The SessionStart hook refreshes a licence that ends within 7 days and applies signed updates your licence covers.

## Commands

`/morana-manifold:queue`, `/morana-manifold:research`, `/morana-manifold:land`, `/morana-manifold:lesson`, `/morana-manifold:status`.
