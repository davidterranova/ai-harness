#!/bin/sh
# cut.sh patch|minor|major releases the next version: it raises that part of Version and commits the
# release to the default branch, with no pull request. release.yaml then tags the commit, and the tag
# publishes the image, the release and the package.
#
# The commit "chore(release): VERSION" sets Version in internal/version/version.go to VERSION, adds the
# "## VERSION" section to docs/releases.md directly below the "## Unreleased" section, and deletes the
# release notes it gathered into it. A release note is a file of docs/releases.d/ named <issue>.md or
# <issue>-<suffix>.md (suffix: lower-case letters, digits, hyphens) that holds one entry. The
# section's body is the notes, by descending issue number and then by name (<issue>.md first), each
# without its leading and trailing blank lines, then the entries left under "## Unreleased" by
# changes made before the notes existed. "## Unreleased" keeps only the pointer to docs/releases.d/.
#
# An entry is one top-level list item ("- " or "* "): a note is one, and each one carried from
# "## Unreleased". Right after its last "**Action:**", in any case, it gives its action level:
# "none.", which ends the entry, or "optional." or "required.", followed by what to do.
# internal/relnotes reads the entries and their levels by the same rules.
#
# Run by .gitea/workflows/cut.yaml, by hand, from a checkout of the default branch with its tags.
# Needs API_URL, REPO, TOKEN and REF_NAME (the branch the run started on); DEFAULT_BRANCH, else it is
# read from the API. TOKEN is the release user's: the one bot allowed to push to the default branch,
# and a user's token, so that the push starts CI and release.yaml (the job's own token starts no
# run). The commit is made through the API: no git credentials, so the token stays out of commands
# and remotes. No tag and no release is made here.
#
# It fails, and commits nothing, when:
#   the argument is not patch, minor or major / not on the default branch /
#   Version is not vMAJOR.MINOR.PATCH / the tag of the new version exists /
#   no "## Unreleased" heading / docs/releases.d/ holds anything but release notes /
#   a note holds only whitespace / a note or an entry still holds "TODO(" or "TODO:" /
#   a note is not one entry / text under "## Unreleased" is in no entry /
#   a note or an entry has no readable action level /
#   no release note and no entry under "## Unreleased" (nothing to release) /
#   the default branch has moved on since the run started /
#   a job of the ci workflow has not passed on the commit released
set -eu
. "$(dirname "$0")/lib.sh"

bump=${1-}
file=docs/releases.md
notes=docs/releases.d
vfile=internal/version/version.go
# The one line under "## Unreleased" that is not an entry: kept there, never released.
pointer='Pending release notes are in `docs/releases.d/`, one file per change: the release gathers them into its section below.'
tab=$(printf '\t')

# no_todo FILE WHAT stops the cut when FILE still holds a "TODO(" or a "TODO:": the release would
# publish it.
no_todo() {
  if grep -Eq 'TODO[(:]' "$1"; then
    die "$2 still holds a TODO: settle it, or say what is open in plain words, nothing created"
  fi
}

# starts_with_entry FILE: the first line of FILE starts a top-level list item.
starts_with_entry() {
  head -n 1 "$1" | grep -q '^[-*] '
}

# action_level FILE prints the action level of the entry: none, optional or required, or nothing when
# it has no readable one. The level comes right after the last "**Action:**", whitespace collapsed,
# in any case: "none." ends the entry, "optional." and "required." are followed by what to do.
action_level() {
  tr '\t\r\n' '   ' < "$1" | awk -v m='**Action:**' '{
    s = $0
    while ((i = index(s, m)) > 0) { s = substr(s, i + length(m)); found = 1 }
    if (!found) exit
    gsub(/ +/, " ", s); sub(/^ /, "", s); sub(/ $/, "", s); s = tolower(s)
    if (s == "none.") print "none"
    else if (s ~ /^optional\. ./) print "optional"
    else if (s ~ /^required\. ./) print "required"
  }'
}

# need_level FILE WHAT stops the cut when the entry in FILE has no readable action level.
need_level() {
  if [ -z "$(action_level "$1")" ]; then
    die "$2 has no readable action level: end it with \"**Action:** none.\", or with \"**Action:** optional.\" or \"**Action:** required.\" and what to do, nothing created"
  fi
}

# next_version VERSION patch|minor|major prints VERSION with that part raised and the lower ones at 0.
next_version() {
  _v=${1#v}
  _major=${_v%%.*}
  _rest=${_v#*.}
  _minor=${_rest%%.*}
  _patch=${_rest#*.}
  case $2 in
    major) echo "v$((_major + 1)).0.0" ;;
    minor) echo "v$_major.$((_minor + 1)).0" ;;
    patch) echo "v$_major.$_minor.$((_patch + 1))" ;;
  esac
}

case "$bump" in
  patch | minor | major) ;;
  *) die "\"$bump\" is not patch, minor or major, nothing created" ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The default branch: DEFAULT_BRANCH, else the repository's as the API gives it.
if [ -z "${DEFAULT_BRANCH:-}" ]; then
  api GET ""
  [ "$STATUS" = 200 ] || api_fail "read the default branch of $REPO"
  DEFAULT_BRANCH=$(jq -r '.default_branch // empty' "$BODY")
  [ -n "$DEFAULT_BRANCH" ] || die "read the default branch of $REPO: the answer names none, nothing created"
fi

[ "${REF_NAME:-}" = "$DEFAULT_BRANCH" ] ||
  die "started on \"${REF_NAME:-}\": a release is cut from the default branch ($DEFAULT_BRANCH), nothing created"

current=$(current_version)
is_semver "$current" || die "Version \"$current\" in $vfile is not of the form vMAJOR.MINOR.PATCH, nothing created"
version=$(next_version "$current" "$bump")
if git rev-parse -q --verify "refs/tags/$version" >/dev/null; then
  die "the tag $version exists, nothing created"
fi
grep -q '^## Unreleased' "$file" || die "$file has no \"## Unreleased\" heading: add an entry under one first, nothing created"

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
# The entries, one file each in $work/entries, named in the order of the section.
mkdir "$work/entries"
gathered=
n=0
while IFS="$tab" read -r issue suffix path sha; do
  git cat-file blob "$sha" | trim_blank > "$work/note.md"
  [ -s "$work/note.md" ] || die "the release note $path holds no entry: write it or remove it, nothing created"
  no_todo "$work/note.md" "the release note $path"
  if ! starts_with_entry "$work/note.md" || [ "$(grep -c '^[-*] ' "$work/note.md")" != 1 ]; then
    die "the release note $path is not one entry: make it one top-level list item (\"- \"), and write a second entry as $notes/$issue-<suffix>.md, nothing created"
  fi
  need_level "$work/note.md" "the release note $path"
  cat "$work/note.md" >> "$work/body.md"
  n=$((n + 1))
  cp "$work/note.md" "$work/entries/$(printf '%06d' "$n")"
  gathered="$gathered $path"
done < "$work/notes"
heading=$(sed -n '/^## Unreleased/{p;q;}' "$file")
section "$file" "$heading" | { grep -vxF "$pointer" || true; } | trim_blank > "$work/carried.md"
no_todo "$work/carried.md" "an entry under the \"## Unreleased\" heading of $file"
cat "$work/carried.md" >> "$work/body.md"
[ -s "$work/body.md" ] ||
  die "nothing to release: no release note in $notes/ and no entry under the \"## Unreleased\" heading of $file, nothing created"
carried=$(grep -c '^[-*] ' "$work/carried.md" || true)
# Each carried list item, up to the next one, is an entry. Text above the first would be published as
# part of the last note, after its action level.
if [ -s "$work/carried.md" ] && ! starts_with_entry "$work/carried.md"; then
  die "the text \"$(head -n 1 "$work/carried.md")\" under the \"## Unreleased\" heading of $file is in no entry: make it one, or remove it, nothing created"
fi
awk -v dir="$work/entries" -v n="$n" '
  /^[-*] / { if (out != "") close(out); n++; out = sprintf("%s/%06d", dir, n) }
  { print > out }' "$work/carried.md"

# Every entry has a level. The count of those that ask for action is logged, as a check on the bump.
entries=0
asking=0
for e in "$work/entries/"*; do
  entries=$((entries + 1))
  # A note was checked above, by its name; this names a carried entry.
  need_level "$e" "the entry \"$(head -n 1 "$e")\" under the \"## Unreleased\" heading of $file"
  [ "$(action_level "$e")" = none ] || asking=$((asking + 1))
done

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
log "$version is a $bump release: $asking of $entries entries ask for action in onboarded repositories"

# The commit goes on top of the tip, whatever it is by then: release only the commit this run read, so
# that what is released is what CI passed. A second run started before the first one ended stops here.
sha=$(git rev-parse HEAD)
api GET "/branches/$DEFAULT_BRANCH"
[ "$STATUS" = 200 ] || api_fail "read the tip of $DEFAULT_BRANCH"
tip=$(jq -r '.commit.id // empty' "$BODY")
[ "$tip" = "$sha" ] ||
  die "$DEFAULT_BRANCH is at ${tip:-an unknown commit}, this run started on $sha: run it again, nothing created"

# A job still running is not a pass.
api GET "/commits/$sha/status?limit=100"
[ "$STATUS" = 200 ] || api_fail "read the CI status of $sha"
ci=$(jq -r '[(.statuses // [])[] | select(.context | startswith("ci / "))]
  | if length == 0 then "no job has reported"
    else map(select(.status != "success") | "\(.context): \(.status)") | join(", ") end' "$BODY")
[ -z "$ci" ] || die "CI has not passed on $sha ($ci): run it again once it has, nothing created"

# The contents go to jq in files: as an argument, docs/releases.md passes the size Linux allows for one.
b64() { base64 < "$1" | tr -d '\n'; }
b64 "$work/version.go" > "$work/version.b64"
b64 "$work/releases.md" > "$work/releases.b64"
payload="$work/commit.json"
# Each gathered note is deleted with the blob it had at the tip, so a note merged since is kept.
cut -f 3,4 "$work/notes" | jq -R -s 'split("\n") | map(select(length > 0) | split("\t") | {operation: "delete", path: .[0], sha: .[1]})' > "$work/deletes.json"
jq -n --arg branch "$DEFAULT_BRANCH" --arg msg "chore(release): $version" \
  --arg vpath "$vfile" --arg vsha "$(git rev-parse "HEAD:$vfile")" --rawfile vcontent "$work/version.b64" \
  --arg rpath "$file" --arg rsha "$(git rev-parse "HEAD:$file")" --rawfile rcontent "$work/releases.b64" \
  --slurpfile deletes "$work/deletes.json" \
  '{branch: $branch, message: $msg, files: ([
     {operation: "update", path: $vpath, sha: $vsha, content: $vcontent},
     {operation: "update", path: $rpath, sha: $rsha, content: $rcontent}] + $deletes[0])}' > "$payload"
api POST /contents -H 'Content-Type: application/json' --data-binary "@$payload"
case "$STATUS" in
  200|201) log "committed $version to $DEFAULT_BRANCH: release.yaml tags it, and the tag publishes it" ;;
  *) api_fail "commit $version to $DEFAULT_BRANCH" ;;
esac
