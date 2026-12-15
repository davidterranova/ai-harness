#!/bin/sh
# Prints the Claude Code CLI version pinned in harness/claude.yaml (cli.version), the one place it
# is set (O4 of docs/plans/own-runtime.md). The image build passes it as CLAUDE_CODE_VERSION; the
# build host may not have Go, so this reads the file with awk instead of `harness claude-version`.
# CLAUDE_YAML overrides the file, for tests.
set -eu

file=${CLAUDE_YAML:-$(dirname "$0")/../harness/claude.yaml}
version=$(awk '
  /^cli:/ { in_cli = 1; next }
  /^[^ #]/ { in_cli = 0 }
  in_cli && $1 == "version:" { sub(/[ \t]*#.*/, "", $2); gsub(/["\047]/, "", $2); print $2; exit }
' "$file")

printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$' ||
  { echo "claude-version: no cli.version like 2.1.339 in $file" >&2; exit 1; }
printf '%s\n' "$version"
