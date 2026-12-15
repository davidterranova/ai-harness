#!/bin/sh
# cut.sh VERSION opens the release pull request of VERSION: a branch release/VERSION from the tip of
# the default branch, with one commit that sets Version in internal/version/version.go to VERSION
# and renames the "## Unreleased ..." heading of docs/releases.md to "## VERSION", and a pull
# request "chore(release): VERSION" into the default branch whose description is that section.
# Run by .gitea/workflows/cut.yaml on a manual start, from a checkout of the default branch with
# its tags. Needs API_URL, REPO and TOKEN (the bot's, so that CI runs on the pull request),
# REF_NAME (the branch the run started on) and DEFAULT_BRANCH. The branch and the commit are made
# through the API: no git credentials, so the token stays out of commands and remotes.
#
#   not on the default branch / VERSION not vMAJOR.MINOR.PATCH / not above Version /
#   its tag exists / no "## Unreleased" heading or nothing under it     fails, creates nothing
#   an open pull request for the branch exists                          reports it, succeeds
#   the branch exists without one                                       deleted, made again
set -eu
. "$(dirname "$0")/lib.sh"

version=${1:?usage: cut.sh VERSION}
branch="release/$version"
file=docs/releases.md
vfile=internal/version/version.go

[ "${REF_NAME:-}" = "${DEFAULT_BRANCH:?DEFAULT_BRANCH is not set}" ] ||
  die "started on \"${REF_NAME:-}\": a release is cut from the default branch ($DEFAULT_BRANCH), nothing created"
is_semver "$version" || die "\"$version\" is not of the form vMAJOR.MINOR.PATCH, nothing created"

current=$(current_version)
is_semver "$current" || die "Version \"$current\" in $vfile is not of the form vMAJOR.MINOR.PATCH, nothing created"
if [ "$version" = "$current" ] || [ "$(printf '%s\n%s\n' "$current" "$version" | sort -V | tail -n 1)" != "$version" ]; then
  die "$version is not above Version $current, nothing created"
fi
if git rev-parse -q --verify "refs/tags/$version" >/dev/null; then
  die "the tag $version exists, nothing created"
fi
grep -q '^## Unreleased' "$file" || die "$file has no \"## Unreleased\" heading: add an entry under one first, nothing created"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
sed -E "s/^const Version = \".*\"\$/const Version = \"$version\"/" "$vfile" > "$work/version.go"
awk -v h="## $version" '!done && /^## Unreleased/ { print h; done = 1; next } { print }' "$file" > "$work/releases.md"
section "$work/releases.md" "## $version" > "$work/body.md"
grep -q '[^[:space:]]' "$work/body.md" || die "the Unreleased section of $file has no entry: add one first, nothing created"
log "cutting $version from $current: $(wc -l < "$work/body.md" | tr -d ' ') lines of notes"

# An open pull request for the branch is the work of an earlier run.
page=1
while :; do
  api GET "/pulls?state=open&limit=50&page=$page"
  [ "$STATUS" = 200 ] || api_fail "list the open pull requests"
  [ "$(jq length "$BODY")" -gt 0 ] || break
  open=$(jq -r --arg b "$branch" '[.[] | select(.head.ref == $b)] | first | .html_url // empty' "$BODY")
  if [ -n "$open" ]; then
    log "the release pull request of $version is already open: $open"
    exit 0
  fi
  page=$((page + 1))
done

# Without a pull request a branch is left over from a failed run or a closed pull request.
api GET "/branches/$branch"
case "$STATUS" in
  200)
    api DELETE "/branches/$branch"
    [ "$STATUS" = 204 ] || api_fail "delete the old branch $branch"
    log "deleted the old branch $branch"
    ;;
  404) ;;
  *) api_fail "look up the branch $branch" ;;
esac

b64() { base64 < "$1" | tr -d '\n'; }
payload="$work/commit.json"
jq -n --arg base "$DEFAULT_BRANCH" --arg branch "$branch" --arg msg "chore(release): $version" \
  --arg vpath "$vfile" --arg vsha "$(git rev-parse "HEAD:$vfile")" --arg vcontent "$(b64 "$work/version.go")" \
  --arg rpath "$file" --arg rsha "$(git rev-parse "HEAD:$file")" --arg rcontent "$(b64 "$work/releases.md")" \
  '{branch: $base, new_branch: $branch, message: $msg, files: [
     {operation: "update", path: $vpath, sha: $vsha, content: $vcontent},
     {operation: "update", path: $rpath, sha: $rsha, content: $rcontent}]}' > "$payload"
api POST /contents -H 'Content-Type: application/json' --data-binary "@$payload"
case "$STATUS" in
  200|201) log "committed the release of $version on $branch" ;;
  *) api_fail "commit the release of $version on $branch" ;;
esac

jq -n --arg title "chore(release): $version" --arg head "$branch" --arg base "$DEFAULT_BRANCH" --rawfile body "$work/body.md" \
  '{title: $title, head: $head, base: $base, body: $body}' > "$payload"
api POST /pulls -H 'Content-Type: application/json' --data-binary "@$payload"
[ "$STATUS" = 201 ] || api_fail "open the pull request of $version"
log "opened the release pull request: $(jq -r .html_url "$BODY")"
