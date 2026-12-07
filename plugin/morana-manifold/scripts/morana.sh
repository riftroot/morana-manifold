#!/bin/sh
# Finds the morana command-line tool and hands over. The plugin carries no
# policy; without the tool the guard fails closed with install directions.
bin="${MORANA_BIN:-}"
[ -n "$bin" ] || bin=$(command -v morana 2>/dev/null)
if [ -z "$bin" ] || [ ! -x "$bin" ]; then
  msg="Morana Manifold: the morana command-line tool is not installed (put it on PATH or set MORANA_BIN). See the plugin README."
  if [ "$1 $2" = "hook pretooluse" ]; then
    printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"%s"}}\n' "$msg"
    exit 0
  fi
  echo "$msg" >&2
  [ "$1" = "hook" ] && { echo "$msg"; exit 0; }
  exit 127
fi
exec "$bin" "$@"
