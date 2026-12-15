#!/bin/sh
# Tags the commit with internal/version/version.go's Version, when that tag does not exist yet.
# Run by .gitea/workflows/release.yaml on a push to main that changes version.go. Needs the tags
# fetched, and GITHUB_SHA (else HEAD) is the commit to tag. The tag is made through the API with
# the bot's token (a tag pushed with the job's own token starts no run), so no git credentials.
#
#   Version not vMAJOR.MINOR.PATCH         fails
#   tag exists                             nothing to do (a comment edit, or a rerun)
#   Version below the highest v* tag       fails
#   otherwise                              creates the tag; a 409 means another run made it
set -eu
. "$(dirname "$0")/lib.sh"

version=$(current_version)
log "Version in version.go: ${version:-<none>}"
is_semver "$version" || die "Version \"$version\" is not of the form vMAJOR.MINOR.PATCH: no tag"

if git rev-parse -q --verify "refs/tags/$version" >/dev/null; then
  log "tag $version exists: no tag created"
  exit 0
fi

highest=$(semver_tags | tail -n 1)
if [ -n "$highest" ] && [ "$(printf '%s\n%s\n' "$highest" "$version" | sort -V | tail -n 1)" != "$version" ]; then
  die "Version $version is not above the highest tag $highest: no tag"
fi

sha=${GITHUB_SHA:-$(git rev-parse HEAD)}
payload=$(mktemp)
printf '{"tag_name":"%s","target":"%s","message":"Release %s"}\n' "$version" "$sha" "$version" > "$payload"
api POST /tags -H 'Content-Type: application/json' --data-binary "@$payload"
case "$STATUS" in
  200|201) log "created tag $version on $sha" ;;
  409) log "tag $version was created by another run: no tag created" ;;
  *) api_fail "create tag $version" ;;
esac
