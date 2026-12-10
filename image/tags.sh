#!/bin/sh
# Prints the tags a build of HEAD publishes, one per line, without the -go suffix of the go
# variant. Used by .gitea/workflows/image.yaml, which reads GITHUB_REF:
#   every build          sha-<12-char commit>
#   main                 main, but only while this commit is still main's tip (an older build
#                        finishing last would roll :main back)
#   a v* tag             that version (what onboarded repos pin, D3)
#   any other branch     dev-<branch, with / turned into ->  (a manual run, for testing)
set -eu

echo "sha-$(git rev-parse --short=12 HEAD)"
case "${GITHUB_REF:-}" in
  refs/heads/main)
    if [ "$(git ls-remote origin refs/heads/main | cut -f1)" = "$(git rev-parse HEAD)" ]; then
      echo main
    else
      echo "main has moved on since this commit: leaving :main to the newer build" >&2
    fi ;;
  refs/tags/v*) echo "${GITHUB_REF#refs/tags/}" ;;
  refs/heads/*) printf 'dev-%s\n' "$(printf '%s' "${GITHUB_REF#refs/heads/}" | tr '/' '-')" ;;
esac
