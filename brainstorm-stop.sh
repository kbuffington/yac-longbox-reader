#!/usr/bin/env bash
# Wrapper for the superpowers brainstorming skill's visual-companion
# stop-server.sh -- see brainstorm-start.sh for why this wrapper exists.
# Usage: brainstorm-stop.sh <screen_dir>
set -e
SKILL_DIR="$(ls -d "$HOME"/.claude/plugins/cache/superpowers-marketplace/superpowers/*/skills/brainstorming 2>/dev/null | sort -V | tail -1)"
if [[ -z "$SKILL_DIR" ]]; then
  echo '{"error": "brainstorming skill scripts not found under ~/.claude/plugins/cache"}' >&2
  exit 1
fi
exec "$SKILL_DIR/scripts/stop-server.sh" "$@"
