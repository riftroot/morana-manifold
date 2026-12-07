---
description: Ask the Morana Manifold research route a question
argument-hint: <question>
allowed-tools: Bash(${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh research:*)
---

Run `${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh research "$ARGUMENTS"` and report the answer and the model that gave it. If it fails, show the error verbatim.
