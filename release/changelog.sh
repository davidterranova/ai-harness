#!/bin/sh
# changelog.sh TAG prints the changelog of a release: one entry per pull request merged into main
# since the previous v* tag (the highest below TAG). Needs SERVER_URL and REPO for the links, and
# the tags fetched with the history.
#
# The pull requests are the first-parent merge commits on main ("Merge pull request '<title>' (#n)
# from <branch> into main"), so parts merged into a feature branch and plain commits are not
# there. Titles of type test, chore or docs are left out; a title without a type is kept.
set -eu
. "$(dirname "$0")/lib.sh"

tag=${1:?usage: changelog.sh TAG}
prev=$({ semver_tags; echo "$tag"; } | sort -Vu | awk -v t="$tag" '$0 == t { print p; exit } { p = $0 }')
range=${prev:+$prev..}$tag
pulls="$SERVER_URL/$REPO/pulls"

entries=$(git log --first-parent --merges --format=%s "$range" |
  sed -nE "s/^Merge pull request '(.*)' \(#([0-9]+)\) from [^ ]+ into main\$/\2 \1/p" |
  grep -Ev '^[0-9]+ (test|chore|docs)(\([^)]*\))?!?:' |
  while read -r n title; do
    echo "- $title ([#$n]($pulls/$n))"
  done || true)

if [ -n "$prev" ]; then echo "## Changes since $prev"; else echo "## Changes"; fi
echo
if [ -n "$entries" ]; then
  echo "$entries"
else
  echo "No feature or fix${prev:+ since $prev}."
fi
