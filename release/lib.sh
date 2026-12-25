#!/bin/sh
# Shared by the release scripts (cut.sh, tag.sh, check.sh, changelog.sh, notes.sh, package.sh,
# publish.sh, upload.sh, verify.sh),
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

# The targets a release has an archive for, as os/arch.
release_targets() { echo "linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"; }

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
  call "$_method" "$API_URL/repos/$REPO$_path" "$@"
}

# call METHOD URL [curl args...] is api for any URL (the package registry is not under /repos).
call() {
  _method=$1; _url=$2; shift 2
  STATUS=$(printf 'header = "Authorization: token %s"\n' "$TOKEN" |
    curl -sS -K - -X "$_method" -o "$BODY" -w '%{http_code}' "$@" "$_url") || STATUS=000
}

# section FILE HEADING prints the body of the section whose heading line is exactly HEADING (up to
# the next "## " heading), without leading blank lines.
section() {
  awk -v h="$2" '$0 == h { f = 1; next } f && /^## / { exit } f' "$1" | sed '/./,$!d'
}

# trim_blank copies stdin to stdout without its leading and trailing blank (whitespace-only) lines.
trim_blank() {
  awk 'NF { printf "%s", held; held = ""; seen = 1; print; next } seen { held = held $0 "\n" }'
}

# api_fail WHAT stops with what the platform answered.
api_fail() {
  die "$1: HTTP $STATUS: $(cat "$BODY")"
}
