---
description: Work the team queue unattended, one task at a time, closing each with proof
argument-hint: [how many tasks, default 1] [owner/name]
---

Work tasks from the team's shared queue without a person watching. This is the command a scheduled run starts.

1. Read `$ARGUMENTS`: a number is how many tasks to take (default 1, at most 5); an `owner/name` is the repository. Without one, use the `owner/name` of this repository's git remote.
2. For each task, up to that number:
   1. Call `queue_next` with the `repo`. If it returns no item, say the queue is empty and stop.
   2. Search the team's lessons for the task's topic with `lesson_search` and follow what they say.
   3. Do the work, following the team-queue skill. Run the checks that show it works.
   4. If it is finished, call `queue_done` with the task id and checkable proof: a commit sha, a pull request URL or test output you ran. If it is not finished, do not close it: add a task with `queue_add` that says what is left and why, so the next run or a person picks it up.
   5. If you learned something the next person would want, record it with `lesson_add`.
3. End with one line per task: its id, closed or left open, and the proof or the reason.

Never close a task without proof, and never take a task you were not given by `queue_next`.
