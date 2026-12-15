#!/bin/sh
# notes.sh TAG prints the description of a release: the body of the "## TAG" section of
# docs/releases.md (the migration notes), with its relative links pointed at the same documents at
# the tag, then the changelog (changelog.sh). Needs SERVER_URL and REPO. Fails when the section is
# missing, so a release is never published without its notes.
set -eu
. "$(dirname "$0")/lib.sh"

tag=${1:?usage: notes.sh TAG}
file=docs/releases.md
grep -qxF "## $tag" "$file" || die "$file has no \"## $tag\" section: rename the unreleased heading"

base="$SERVER_URL/$REPO/src/tag/$tag"
section=$(awk -v h="## $tag" '$0 == h { f = 1; next } f && /^## / { exit } f' "$file" |
  sed '/./,$!d' |
  sed -E -e "s|\]\(\.\./|](${base}/|g" \
         -e "s|\]\(([^)#:/ ][^):]*)\)|](${base}/docs/\1)|g")
printf '%s\n\n' "$section"
sh "$(dirname "$0")/changelog.sh" "$tag"
