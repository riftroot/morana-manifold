---
description: Land this branch as one commit on trunk through the Morana Manifold land flow
argument-hint: --test "<test command>" [--task <id>] [--message "<subject>"]
allowed-tools: Bash(${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh land:*), Bash(git status:*), Bash(git log:*)
---

1. Check `git status`; the tree must be clean.
2. Run `${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh land --dry-run $ARGUMENTS` and show the verdict.
3. If the dry run only reports that commits need squashing, or passes, run `${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh land $ARGUMENTS`.
4. If the core refuses, fix each listed problem (rebase, commit, make the tests pass) and run it again. Never push trunk by hand; the guard refuses it.

Report the landed sha and, with `--task`, that the queue item closed.
