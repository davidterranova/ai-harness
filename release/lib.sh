#!/bin/sh
# Shared by the release scripts (tag.sh, check.sh, changelog.sh, notes.sh, package.sh, publish.sh),
# which run from the repository root. Source it; it sets nothing but functions and BODY.
#
# The platform API needs API_URL (".../api/v1"), REPO (owner/name) and TOKEN in the environment.

log() { echo "release: $*"; }
die() { echo "release: $*" >&2; exit 1; }

# The Version constant of internal/version/version.go, empty when there is none.
current_version() {
  sed -n 's/^const Version = "\(.*\)"$/\1/p' internal/version/version.go
}

# vMAJOR.MINOR.PATCH, no pre-release or build suffix, no leading zeros.
is_semver() {
  printf '%s\n' "$1" | grep -Eq '^v(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}$'
}

# The v* tags that are releases, lowest first.
semver_tags() {
  git tag -l 'v*' | grep -E '^v(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}$' | sort -V || true
}

BODY=$(mktemp)

# api METHOD PATH [curl args...] calls the repository API: STATUS is the HTTP status (000 when
# there was none) and BODY holds the response. The token goes to curl through its config on stdin,
# never on a command line, in a URL or in a git remote.
api() {
  _method=$1; _path=$2; shift 2
  STATUS=$(printf 'header = "Authorization: token %s"\n' "$TOKEN" |
    curl -sS -K - -X "$_method" -o "$BODY" -w '%{http_code}' "$@" "$API_URL/repos/$REPO$_path") || STATUS=000
}

# api_fail WHAT stops with what the platform answered.
api_fail() {
  die "$1: HTTP $STATUS: $(cat "$BODY")"
}
