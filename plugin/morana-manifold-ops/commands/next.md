---
description: Claim the next task from the team queue and start on it
argument-hint: [owner/name]
---

Claim the next task from the team's shared queue.

1. Work out the repository: use `$ARGUMENTS` if it is given, otherwise the `owner/name` of this repository's git remote.
2. Call the `queue_next` tool with that `repo`.
3. If it returns no item, say the queue is empty and stop.
4. Otherwise show the task's id, title and body. Search the team's lessons for its topic with `lesson_search`, then start the work, following the team-queue skill.
