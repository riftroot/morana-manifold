---
description: Record a lesson for the team, or search the team's lessons
argument-hint: add <title> | <words to search for>
---

Work with the team's shared lessons.

- If `$ARGUMENTS` starts with `add`, write a lesson from this session: call `lesson_add` with a `title` (the symptom, as someone would search for it), a `body` (what you saw, the cause, the fix, how to recognise it again) and a few lowercase `tags`. Use the rest of `$ARGUMENTS` as the title if it is given, and never include credentials or customer data.
- Otherwise call `lesson_search` with `$ARGUMENTS` as `q` and summarise what comes back. With no arguments, ask what to search for.
