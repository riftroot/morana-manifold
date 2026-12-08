# Morana Manifold

Guardrails, research and a shared task queue for AI coding agents, from Rift Root LLC.

This repository holds the parts that run on your machine or in your tools:

| Path | What it is |
|---|---|
| `plugin/morana-manifold` | The Claude Code plugin: Guard Local (free, runs offline), research, the task queue and the land flow. |
| `plugin/morana-manifold-ops` | The Ops plugin for teams: a shared task queue and shared lessons. |
| `cli/` | The `morana` command the plugins call (Go). |
| `n8n/` | The n8n community node (MIT). |
| `docs/` | Connector and team setup guides. |

Hosted features (Research, hosted Guard, Ops) need a plan: see https://moranamanifold.com/pricing.

## Install

Install the `morana` command first (needs Go); the plugin calls it, and without it the guard refuses every command and says why.

```
go install github.com/riftroot/morana-manifold/cli/cmd/morana@latest
morana guard install
```

Then, in Claude Code:

```
/plugin marketplace add riftroot/morana-manifold
/plugin install morana-manifold@morana-manifold
```

`morana guard install` checks the rules on your machine and asks once whether to register for free; press Enter to skip.

## Licence

The n8n node under `n8n/` is MIT licensed (`n8n/LICENSE`). Everything else is © Rift Root LLC, all rights reserved; you may read it and run it with Morana Manifold.
