#!/bin/sh
# cut.sh VERSION opens the release pull request of VERSION: a branch release/VERSION from the tip of
# the default branch, with one commit, and a pull request "chore(release): VERSION" into the default
# branch whose description is the new "## VERSION" section of docs/releases.md.
#
# The commit sets Version in internal/version/version.go to VERSION, adds the "## VERSION" section
# to docs/releases.md directly below the "## Unreleased" section, and deletes the release notes it
# gathered into it. A release note is a file of docs/releases.d/ named <issue>.md or
# <issue>-<suffix>.md (suffix: lower-case letters, digits, hyphens) that holds one entry. The
# section's body is the notes, by descending issue number and then by name (<issue>.md first), each
# without its leading and trailing blank lines, then the entries left under "## Unreleased" by
# changes made before the notes existed. "## Unreleased" keeps only the pointer to docs/releases.d/.
#
# Run by .gitea/workflows/cut.yaml on a manual start, from a checkout of the default branch with
# its tags. Needs API_URL, REPO and TOKEN (the bot's, so that CI runs on the pull request),
# REF_NAME (the branch the run started on) and DEFAULT_BRANCH. The branch and the commit are made
# through the API: no git credentials, so the token stays out of commands and remotes.
#
#   not on the default branch / VERSION not vMAJOR.MINOR.PATCH / not above Version /
#   its tag exists / no "## Unreleased" heading /
#   docs/releases.d/ holds anything but release notes / a note holds only whitespace /
#   no release note and no entry under "## Unreleased"                 fails, creates nothing
#   an open pull request for the branch exists                          reports it, succeeds
#   the branch exists without one                                       deleted, made again
set -eu
. "$(dirname "$0")/lib.sh"

version=${1:?usage: cut.sh VERSION}
branch="release/$version"
file=docs/releases.md
notes=docs/releases.d
vfile=internal/version/version.go
# The one line under "## Unreleased" that is not an entry: kept there, never released.
pointer='Pending release notes are in `docs/releases.d/`, one file per change: the release gathers them into its section below.'
tab=$(printf '\t')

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

# The release notes of the tip, one "<issue> .<suffix> <path> <blob sha>" line each (tab-separated),
# in release order. Anything else in the folder, a subdirectory included, stops the cut.
git ls-tree HEAD -- "$notes/" > "$work/tree"
: > "$work/unsorted"
while IFS="$tab" read -r meta path; do
  name=${path#"$notes/"}
  mode=${meta%% *}
  rest=${meta#* }
  type=${rest%% *}
  sha=${rest#* }
  if [ "$type" != blob ] || [ "$mode" = 120000 ] || ! printf '%s\n' "$name" | grep -Eq '^[1-9][0-9]*(-[a-z0-9-]+)?\.md$'; then
    die "$notes/ holds \"$name\", which is not a release note (<issue>.md or <issue>-<suffix>.md): rename or remove it, nothing created"
  fi
  stem=${name%.md}
  issue=${stem%%-*}
  suffix=${stem#"$issue"}
  # The suffix key starts with a dot, so that it is never empty (read would drop the field) and
  # <issue>.md sorts before <issue>-<suffix>.md.
  printf '%s\t.%s\t%s\t%s\n' "$issue" "${suffix#-}" "$path" "$sha" >> "$work/unsorted"
done < "$work/tree"
LC_ALL=C sort -t "$tab" -k1,1nr -k2,2 "$work/unsorted" > "$work/notes"

# The body of the new section: the notes, then the entries left under "## Unreleased".
: > "$work/body.md"
gathered=
while IFS="$tab" read -r issue suffix path sha; do
  git cat-file blob "$sha" | trim_blank > "$work/note.md"
  [ -s "$work/note.md" ] || die "the release note $path holds no entry: write it or remove it, nothing created"
  cat "$work/note.md" >> "$work/body.md"
  gathered="$gathered $path"
done < "$work/notes"
heading=$(sed -n '/^## Unreleased/{p;q;}' "$file")
section "$file" "$heading" | { grep -vxF "$pointer" || true; } | trim_blank > "$work/carried.md"
cat "$work/carried.md" >> "$work/body.md"
[ -s "$work/body.md" ] ||
  die "no release note in $notes/ and no entry under the \"## Unreleased\" heading of $file: add a note ($notes/<issue>.md) first, nothing created"
carried=$(grep -c '^[-*] ' "$work/carried.md" || true)

sed -E "s/^const Version = \".*\"\$/const Version = \"$version\"/" "$vfile" > "$work/version.go"
awk -v h="$heading" -v p="$pointer" -v v="## $version" -v body="$work/body.md" '
  !done && $0 == h {
    print; print ""; print p; print ""; print v; print ""
    while ((getline line < body) > 0) print line
    skip = 1; done = 1; next
  }
  skip && /^## / { print ""; skip = 0 }
  skip { next }
  { print }' "$file" > "$work/releases.md"
if [ -n "$gathered" ]; then gathered="the release notes$gathered"; else gathered="no release note"; fi
log "cutting $version from $current: gathered $gathered; carried $carried entries from under \"## Unreleased\""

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
# Each gathered note is deleted with the blob it had at the tip, so a note merged since is kept.
cut -f 3,4 "$work/notes" | jq -R -s 'split("\n") | map(select(length > 0) | split("\t") | {operation: "delete", path: .[0], sha: .[1]})' > "$work/deletes.json"
jq -n --arg base "$DEFAULT_BRANCH" --arg branch "$branch" --arg msg "chore(release): $version" \
  --arg vpath "$vfile" --arg vsha "$(git rev-parse "HEAD:$vfile")" --arg vcontent "$(b64 "$work/version.go")" \
  --arg rpath "$file" --arg rsha "$(git rev-parse "HEAD:$file")" --arg rcontent "$(b64 "$work/releases.md")" \
  --slurpfile deletes "$work/deletes.json" \
  '{branch: $base, new_branch: $branch, message: $msg, files: ([
     {operation: "update", path: $vpath, sha: $vsha, content: $vcontent},
     {operation: "update", path: $rpath, sha: $rsha, content: $rcontent}] + $deletes[0])}' > "$payload"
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
