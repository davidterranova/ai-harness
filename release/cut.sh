#!/bin/sh
# cut.sh VERSION opens the release pull request of VERSION: a branch release/VERSION from the tip of
# the default branch, with one commit, and a pull request "chore(release): VERSION" into the default
# branch whose description is the new "## VERSION" section of docs/releases.md, its entries reordered
# (see below).
#
# The commit sets Version in internal/version/version.go to VERSION, adds the "## VERSION" section
# to docs/releases.md directly below the "## Unreleased" section, and deletes the release notes it
# gathered into it. A release note is a file of docs/releases.d/ named <issue>.md or
# <issue>-<suffix>.md (suffix: lower-case letters, digits, hyphens) that holds one entry. The
# section's body is the notes, by descending issue number and then by name (<issue>.md first), each
# without its leading and trailing blank lines, then the entries left under "## Unreleased" by
# changes made before the notes existed. "## Unreleased" keeps only the pointer to docs/releases.d/.
#
# An entry is one top-level list item ("- " or "* "): a note is one, and each one carried from
# "## Unreleased". Right after its last "**Action:**", in any case, it gives its action level:
# "none.", which ends the entry, or "optional." or "required.", followed by what to do. The pull
# request's description lists the entries that ask for action in onboarded repositories (optional or
# required) first, then the others, each group in the order of the section (which keeps its own
# order). internal/relnotes reads the entries and their levels by the same rules.
#
# cut.sh with no argument is the scheduled run, or a manual one with no version: it picks VERSION
# itself, from Version, once entries wait and no release pull request (one from a release/vMAJOR.MINOR.PATCH branch of this
# repository) is open: the next patch when the level of every entry is "none", else the next minor.
# Never the next major. Its description starts with a line naming the version, the bump and how
# many entries ask for action. From there it runs as cut.sh VERSION. It writes one line starting
# with "release: scheduled:" that gives its outcome.
#
# Run by .gitea/workflows/cut.yaml, on a manual start with or without the version, or weekly with
# none, from a checkout of the default branch with its tags. Needs API_URL, REPO and TOKEN (the
# bot's, so that CI runs on the pull request) and REF_NAME (the branch the run started on); DEFAULT_BRANCH, else
# it is read from the API. The branch and the commit are made through the API: no git credentials,
# so the token stays out of commands and remotes. No tag and no release is made here.
#
#   not on the default branch / VERSION not vMAJOR.MINOR.PATCH / not above Version /
#   its tag exists / no "## Unreleased" heading /
#   docs/releases.d/ holds anything but release notes / a note holds only whitespace /
#   a note or an entry under "## Unreleased" still holds "TODO(" or "TODO:" /
#   a note is not one entry / text under "## Unreleased" is in no entry /
#   a note or an entry under "## Unreleased" has no readable action level /
#   no release note and no entry under "## Unreleased" (with VERSION)   fails, creates nothing
#   no release note and no entry under "## Unreleased" (scheduled)      says so, succeeds
#   a release pull request of any version is open (scheduled)           reports it, succeeds
#   an open pull request for the branch exists                          reports it, succeeds
#   the branch exists without one                                       deleted, made again
set -eu
. "$(dirname "$0")/lib.sh"

scheduled=
[ $# -gt 0 ] || scheduled=1
version=${1-}
file=docs/releases.md
notes=docs/releases.d
vfile=internal/version/version.go
# The one line under "## Unreleased" that is not an entry: kept there, never released.
pointer='Pending release notes are in `docs/releases.d/`, one file per change: the release gathers them into its section below.'
tab=$(printf '\t')

# tag_free VERSION stops the cut when the tag VERSION exists.
tag_free() {
  if git rev-parse -q --verify "refs/tags/$1" >/dev/null; then
    die "the tag $1 exists, nothing created"
  fi
}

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

# next_version VERSION patch|minor prints the next patch or the next minor (patch 0) of VERSION.
next_version() {
  _v=${1#v}
  _major=${_v%%.*}
  _rest=${_v#*.}
  _minor=${_rest%%.*}
  _patch=${_rest#*.}
  case $2 in
    patch) echo "v$_major.$_minor.$((_patch + 1))" ;;
    minor) echo "v$_major.$((_minor + 1)).0" ;;
  esac
}

# release_pr_open REGEX prints the URL of an open pull request from a branch of this repository
# whose name matches REGEX, or nothing. A fork's branch of that name is not one; a pull request
# whose head repository the platform does not give counts.
release_pr_open() {
  _page=1
  while :; do
    api GET "/pulls?state=open&limit=50&page=$_page"
    [ "$STATUS" = 200 ] || api_fail "list the open pull requests"
    [ "$(jq length "$BODY")" -gt 0 ] || return 0
    _open=$(jq -r --arg re "$1" --arg repo "$REPO" '[.[] | select((.head.ref // "" | test($re))
      and (.head.repo.full_name // $repo) == $repo)] | first | .html_url // empty' "$BODY")
    if [ -n "$_open" ]; then
      echo "$_open"
      return 0
    fi
    _page=$((_page + 1))
  done
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The default branch: DEFAULT_BRANCH, else the repository's as the API gives it (a scheduled run
# may start without it).
if [ -z "${DEFAULT_BRANCH:-}" ]; then
  api GET ""
  [ "$STATUS" = 200 ] || api_fail "read the default branch of $REPO"
  DEFAULT_BRANCH=$(jq -r '.default_branch // empty' "$BODY")
  [ -n "$DEFAULT_BRANCH" ] || die "read the default branch of $REPO: the answer names none, nothing created"
fi

[ "${REF_NAME:-}" = "$DEFAULT_BRANCH" ] ||
  die "started on \"${REF_NAME:-}\": a release is cut from the default branch ($DEFAULT_BRANCH), nothing created"
[ -n "$scheduled" ] || is_semver "$version" || die "\"$version\" is not of the form vMAJOR.MINOR.PATCH, nothing created"

current=$(current_version)
is_semver "$current" || die "Version \"$current\" in $vfile is not of the form vMAJOR.MINOR.PATCH, nothing created"
if [ -z "$scheduled" ]; then
  if [ "$version" = "$current" ] || [ "$(printf '%s\n%s\n' "$current" "$version" | sort -V | tail -n 1)" != "$version" ]; then
    die "$version is not above Version $current, nothing created"
  fi
  tag_free "$version"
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
if [ ! -s "$work/body.md" ]; then
  [ -n "$scheduled" ] ||
    die "no release note in $notes/ and no entry under the \"## Unreleased\" heading of $file: add a note ($notes/<issue>.md) first, nothing created"
  log "scheduled: nothing waits for a release: no release note in $notes/ and no entry under the \"## Unreleased\" heading of $file, nothing created"
  exit 0
fi
carried=$(grep -c '^[-*] ' "$work/carried.md" || true)
# Each carried list item, up to the next one, is an entry. Text above the first would be published as
# part of the last note, after its action level.
if [ -s "$work/carried.md" ] && ! starts_with_entry "$work/carried.md"; then
  die "the text \"$(head -n 1 "$work/carried.md")\" under the \"## Unreleased\" heading of $file is in no entry: make it one, or remove it, nothing created"
fi
awk -v dir="$work/entries" -v n="$n" '
  /^[-*] / { if (out != "") close(out); n++; out = sprintf("%s/%06d", dir, n) }
  { print > out }' "$work/carried.md"

# The entries that ask for action, then the others, each in the order of the section.
: > "$work/ask.md"
: > "$work/noask.md"
entries=0
asking=0
for e in "$work/entries/"*; do
  entries=$((entries + 1))
  # A note was checked above, by its name; this names a carried entry.
  need_level "$e" "the entry \"$(head -n 1 "$e")\" under the \"## Unreleased\" heading of $file"
  if [ "$(action_level "$e")" = none ]; then
    trim_blank < "$e" >> "$work/noask.md"
  else
    asking=$((asking + 1))
    trim_blank < "$e" >> "$work/ask.md"
  fi
done

if [ -n "$scheduled" ]; then
  open=$(release_pr_open '^release/v(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}$')
  if [ -n "$open" ]; then
    log "scheduled: a release pull request is open, $open: merge or close it first, nothing created"
    exit 0
  fi
  if [ "$asking" -eq 0 ]; then
    bump=patch
    rule="the action level of all $entries entries is none"
  else
    bump=minor
    rule="the action level of $asking of $entries entries is optional or required"
  fi
  version=$(next_version "$current" "$bump")
  log "scheduled: cutting $version, a $bump release after $current: $rule"
  tag_free "$version"
  printf 'Release %s, a %s release, the version picked by the cut: %s of %s entries ask for action in onboarded repositories.\n\n' \
    "$version" "$bump" "$asking" "$entries" > "$work/pr.md"
else
  : > "$work/pr.md"
fi
cat "$work/ask.md" "$work/noask.md" >> "$work/pr.md"
branch="release/$version"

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
open=$(release_pr_open "^$(printf '%s' "$branch" | sed 's/\./\\./g')\$")
if [ -n "$open" ]; then
  log "the release pull request of $version is already open: $open"
  exit 0
fi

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

# The contents go to jq in files: as an argument, docs/releases.md passes the size Linux allows for one.
b64() { base64 < "$1" | tr -d '\n'; }
b64 "$work/version.go" > "$work/version.b64"
b64 "$work/releases.md" > "$work/releases.b64"
payload="$work/commit.json"
# Each gathered note is deleted with the blob it had at the tip, so a note merged since is kept.
cut -f 3,4 "$work/notes" | jq -R -s 'split("\n") | map(select(length > 0) | split("\t") | {operation: "delete", path: .[0], sha: .[1]})' > "$work/deletes.json"
jq -n --arg base "$DEFAULT_BRANCH" --arg branch "$branch" --arg msg "chore(release): $version" \
  --arg vpath "$vfile" --arg vsha "$(git rev-parse "HEAD:$vfile")" --rawfile vcontent "$work/version.b64" \
  --arg rpath "$file" --arg rsha "$(git rev-parse "HEAD:$file")" --rawfile rcontent "$work/releases.b64" \
  --slurpfile deletes "$work/deletes.json" \
  '{branch: $base, new_branch: $branch, message: $msg, files: ([
     {operation: "update", path: $vpath, sha: $vsha, content: $vcontent},
     {operation: "update", path: $rpath, sha: $rsha, content: $rcontent}] + $deletes[0])}' > "$payload"
api POST /contents -H 'Content-Type: application/json' --data-binary "@$payload"
case "$STATUS" in
  200|201) log "committed the release of $version on $branch" ;;
  *) api_fail "commit the release of $version on $branch" ;;
esac

jq -n --arg title "chore(release): $version" --arg head "$branch" --arg base "$DEFAULT_BRANCH" --rawfile body "$work/pr.md" \
  '{title: $title, head: $head, base: $base, body: $body}' > "$payload"
api POST /pulls -H 'Content-Type: application/json' --data-binary "@$payload"
[ "$STATUS" = 201 ] || api_fail "open the pull request of $version"
log "opened the release pull request: $(jq -r .html_url "$BODY")"
