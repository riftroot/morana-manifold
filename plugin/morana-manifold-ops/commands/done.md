---
description: Close a team task with proof
argument-hint: <task id> <proof: sha, test output or URL>
---

Close a task in the team's shared queue.

1. Take the task id and the proof from `$ARGUMENTS`. If either is missing, ask for it. If the proof is only "done" or a claim without something checkable, ask for a commit sha, a pull request URL, test output you have run, or a URL.
2. Work out the repository from this repository's git remote (`owner/name`).
3. Call the `queue_done` tool with `repo`, `id` and `proof`.
4. Report the result. If the tool refuses, show its message and do not retry with different proof.
