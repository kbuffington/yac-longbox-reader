#!/usr/bin/env bash
# Wrapper for the superpowers brainstorming skill's visual-companion server,
# kept local to this repo so Claude Code's Bash permission prompts approve a
# stable local path instead of re-approving the long, version-numbered
# plugin-cache path (~/.claude/plugins/cache/.../superpowers/<version>/...)
# on every call. Forwards all args to the real start-server.sh; always pins
# --project-dir to this repo so session files land in .superpowers/brainstorm/
# (gitignored) instead of /tmp.
set -e
REPO_DIR="$(cd "$(dirname "$0")" && pwd)"
SKILL_DIR="$(ls -d "$HOME"/.claude/plugins/cache/superpowers-marketplace/superpowers/*/skills/brainstorming 2>/dev/null | sort -V | tail -1)"
if [[ -z "$SKILL_DIR" ]]; then
  echo '{"error": "brainstorming skill scripts not found under ~/.claude/plugins/cache"}' >&2
  exit 1
fi
exec "$SKILL_DIR/scripts/start-server.sh" --project-dir "$REPO_DIR" "$@"
