---
name: team-lessons
description: Use before starting work on a bug, a flaky test, a deploy or anything that may have gone wrong before, and after fixing something that surprised you. Searches and records the team's shared lessons so the next person does not repeat the mistake.
---

# Team lessons

One lesson library is shared by every seat on the team.

## Search before you start

Call `lesson_search` with the words someone would have used: the error text, the tool, the subsystem. Try two or three phrasings before concluding there is nothing. Read what comes back and apply it; mention to the person which lesson changed your approach.

## Record after a fix

When a fix took longer than it should have, or the cause was not what it looked like, call `lesson_add`:

- `title`: the symptom as someone would search for it ("Deploy succeeds but the old build serves").
- `body`: what you saw, the actual cause, the fix, and how to tell it is this problem next time. Include the exact error text.
- `tags`: a few lowercase words (the tool, the area).

Write for a teammate who has not seen this session. One lesson per cause. Never put credentials, tokens or customer data in a lesson: the whole team can read it.
