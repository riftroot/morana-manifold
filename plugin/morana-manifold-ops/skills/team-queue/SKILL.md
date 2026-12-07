---
name: team-queue
description: Use when picking up, working or closing a task from the team's shared queue, when asked "what should I work on next", "claim a task", "mark this done", or when adding work the team should see. Covers picking, working and closing shared tasks with proof.
---

# Team queue

Every seat on the team sees one queue per repository. Tasks are identified by repository (`owner/name`) and a number.

## Pick

1. Call `queue_list` with `status: "open"` to see what is waiting, if the person wants to choose.
2. Call `queue_next` to claim the oldest open task. The claim is atomic: two people never get the same task. If it returns `item: null`, the queue is empty; say so and stop.
3. Search the team's lessons for the task's topic before you start (see the team-lessons skill).

## Work

- Treat the task's title and body as the brief. If it is unclear, ask the person; do not guess.
- Work on a branch and commit as you go.
- A claimed task stays claimed until someone closes it. If you cannot finish, tell the person and leave a note in the task's repository or with the team; do not close it.

## Close with proof

Call `queue_done` with the task `id` and `proof`. Proof is something a teammate can check without asking you: a commit sha or pull request URL, the passing test output, or the URL of the deployed change. Never close a task with "done", with a guess, or with output you did not run. The tool refuses a task that is already closed and one that is not in this repository.

## Add

Call `queue_add` with `repo`, a short imperative `title` and a `body` that says what done looks like. Add work you find along the way instead of fixing it silently, so the team sees it.
