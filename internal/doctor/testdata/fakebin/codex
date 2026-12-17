#!/bin/sh
# Generic fake CLI for internal/doctor's backend tests, installed under
# several names (claude/codex/opencode/gemini/agy) as copies. Behavior is
# driven by env vars prefixed with the uppercased binary name — e.g. for
# `opencode`: FAKE_OPENCODE_VERSION_STDOUT/_EXIT, FAKE_OPENCODE_AUTH_EXIT;
# for `claude auth status`: FAKE_CLAUDE_AUTH_STATUS_STDOUT/_EXIT; for
# `codex login status`: FAKE_CODEX_LOGIN_STATUS_STDOUT/_EXIT.
name=$(basename "$0")
upper=$(echo "$name" | tr '[:lower:]' '[:upper:]')

case "$1" in
  --version)
    eval "exit_code=\${FAKE_${upper}_VERSION_EXIT:-0}"
    eval "stdout=\${FAKE_${upper}_VERSION_STDOUT:-\"$name version 1.0.0\"}"
    printf '%s\n' "$stdout"
    exit "$exit_code"
    ;;
  auth)
    if [ "$2" = "list" ]; then
      eval "exit_code=\${FAKE_${upper}_AUTH_EXIT:-0}"
      eval "stdout=\${FAKE_${upper}_AUTH_STDOUT:-}"
      eval "stderr=\${FAKE_${upper}_AUTH_STDERR:-}"
      [ -n "$stdout" ] && printf '%s\n' "$stdout"
      [ -n "$stderr" ] && printf '%s\n' "$stderr" >&2
      exit "$exit_code"
    fi
    if [ "$2" = "status" ]; then
      eval "exit_code=\${FAKE_${upper}_AUTH_STATUS_EXIT:-0}"
      eval "stdout=\${FAKE_${upper}_AUTH_STATUS_STDOUT:-'{\"loggedIn\": true, \"authMethod\": \"claude.ai\"}'}"
      printf '%s\n' "$stdout"
      exit "$exit_code"
    fi
    echo "fake $name: unhandled auth subcommand: $*" >&2
    exit 127
    ;;
  login)
    if [ "$2" = "status" ]; then
      eval "exit_code=\${FAKE_${upper}_LOGIN_STATUS_EXIT:-0}"
      eval "stdout=\${FAKE_${upper}_LOGIN_STATUS_STDOUT:-\"Logged in using ChatGPT\"}"
      printf '%s\n' "$stdout" >&2
      exit "$exit_code"
    fi
    echo "fake $name: unhandled login subcommand: $*" >&2
    exit 127
    ;;
  *)
    echo "fake $name: unhandled args: $*" >&2
    exit 127
    ;;
esac
