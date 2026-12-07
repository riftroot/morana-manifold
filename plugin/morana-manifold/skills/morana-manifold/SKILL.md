---
name: morana-manifold
description: Use when working in a repo with the Morana Manifold plugin enabled - picking the next task, researching a question, recording a lesson, checking what is active, or landing finished work. Covers the queue -> work -> one-commit land loop and what the guard refuses.
---

# Morana Manifold workflow

Morana Manifold works on one machine and one repo. Its rules and models live on the Morana Manifold service; the plugin only calls the `morana` command.

## The loop

1. `/morana-manifold:queue next` claims the oldest open task.
2. Search lessons before you start: `/morana-manifold:lesson search "<topic>"`.
3. Do the work on a branch. Commit as often as you like.
4. Land once: `/morana-manifold:land --test "<the repo's test command>" --task <id>`. The flow runs the tests, checks the result with Morana Manifold, squashes to one commit, pushes the branch and fast-forwards trunk, then closes the task with the landed sha as proof.
5. Record anything that surprised you: `/morana-manifold:lesson add --title ... --body ...`.
6. `/morana-manifold:status` shows the licence and which guard rules are active.

## The guard

Every shell command and file write is checked before it runs, on this machine. Guard Local (free, no account) refuses direct and force pushes to trunk, `--no-verify` and hook bypasses, secret literals, and asks before commands that discard uncommitted work. Guard Lifetime adds piping a download into a shell, credentials in git URLs, recursive deletes of root or home, edits to git's own files and worktree locks (`morana guard lock`). Plans with hosted guard also apply your account's learned rules. A refusal names its rule. Fix the cause and don't try to get round it.
