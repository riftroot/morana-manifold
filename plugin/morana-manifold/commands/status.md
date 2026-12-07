---
description: Show which Morana Manifold features are active on this machine
allowed-tools: Bash(${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh status:*)
---

Run `${CLAUDE_PLUGIN_ROOT}/scripts/morana.sh status` and report it as is: who the licence is for, which guard rules are active (Guard Local or Guard Lifetime, hosted rules or not) and when the licence ends. If it says there is no licence, say that Guard Local is active and that nothing else is needed for it.
