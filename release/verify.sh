#!/bin/sh
# verify.sh TAG checks what a release published, as a user gets it: with no token, from the public
# URLs. It changes nothing, and names every problem it finds before it fails:
#   the tag         TAG is on the checked-out commit
#   the release     exists, is not a draft, and holds each expected file once and nothing else
#   the files       download from the release and from the package, are the same bytes in both, and
#                   match the checksum file, which has a line for each of them
#   the binary      the archive of this machine's platform runs and says it is TAG
#   the image       IMAGE:TAG and IMAGE:TAG-go exist for amd64 and arm64
# Run by the verify job of .gitea/workflows/image.yaml, from a checkout of the tag; or by hand. Needs
# API_URL, SERVER_URL and REPO, jq, tar and docker (buildx). PACKAGE_OWNER (default ai-bot) owns the
# package, IMAGE (default <server host>/ai-bot/harness-runner) names the image.
set -eu
. "$(dirname "$0")/lib.sh"

tag=${1:?usage: verify.sh TAG}
is_semver "$tag" || die "\"$tag\" is not of the form vMAJOR.MINOR.PATCH"
image=${IMAGE:-${SERVER_URL#*://}/ai-bot/harness-runner}
work=$(mktemp -d)
trap 'rm -rf "$work" "$BODY"' EXIT
mkdir "$work/release" "$work/package"

problems=0
bad() { echo "release: verify: $*" >&2; problems=$((problems + 1)); }

# fetch URL FILE downloads URL without a token; STATUS is the HTTP status, 000 when there was none.
fetch() {
  STATUS=$(curl -sSL --retry 3 -X GET -o "$2" -w '%{http_code}' "$1" </dev/null) || STATUS=000
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1
}

api_url="$API_URL/repos/$REPO"
fetch "$api_url/tags/$tag" "$work/tag.json"
if [ "$STATUS" = 200 ]; then
  sha=$(jq -r '.commit.sha // empty' "$work/tag.json")
  head=$(git rev-parse HEAD)
  if [ "$sha" = "$head" ]; then log "verify: the tag $tag is on $head"; else bad "the tag $tag is on $sha, not on the checked-out $head"; fi
else
  bad "read the tag $tag: HTTP $STATUS"
fi

sums="harness_${tag}_checksums.txt"
expected="$sums install.sh"
for target in $(release_targets); do
  expected="$expected harness_${tag}_${target%/*}_${target#*/}.tar.gz"
done
printf '%s\n' $expected | LC_ALL=C sort > "$work/expected"

fetch "$api_url/releases/tags/$tag" "$work/release.json"
if [ "$STATUS" = 200 ]; then
  [ "$(jq -r .draft "$work/release.json")" = false ] || bad "the release $tag is a draft"
  jq -r '.assets[]?.name' "$work/release.json" | LC_ALL=C sort > "$work/assets"
  if cmp -s "$work/expected" "$work/assets"; then
    log "verify: the release $tag holds its $(grep -c . "$work/expected") files"
  else
    bad "the release $tag holds [$(paste -s -d ' ' "$work/assets")], want [$(paste -s -d ' ' "$work/expected")]"
  fi
else
  bad "read the release $tag: HTTP $STATUS"
fi

# The checksum file comes first in $expected, so the others are checked against it.
for name in $expected; do
  ok=1
  for from in release package; do
    case $from in
      release) url="$SERVER_URL/$REPO/releases/download/$tag/$name" ;;
      package) url="$SERVER_URL/api/packages/${PACKAGE_OWNER:-ai-bot}/generic/harness/$tag/$name" ;;
    esac
    fetch "$url" "$work/$from/$name"
    if [ "$STATUS" != 200 ]; then
      bad "download $name from the $from: HTTP $STATUS"
      rm -f "$work/$from/$name"
      ok=
    fi
  done
  [ -n "$ok" ] || continue
  if ! cmp -s "$work/release/$name" "$work/package/$name"; then
    bad "$name differs between the release and the package"
    continue
  fi
  [ "$name" != "$sums" ] || continue
  want=$(awk -v n="$name" '$2 == n { print $1 }' "$work/release/$sums" 2>/dev/null || true)
  if [ -z "$want" ]; then
    bad "$sums has no line for $name"
  elif [ "$(sha256 "$work/release/$name")" != "$want" ]; then
    bad "$name does not match its checksum in $sums"
  else
    log "verify: $name downloads from both places and matches its checksum"
  fi
done

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in x86_64 | amd64) arch=amd64 ;; *) arch=arm64 ;; esac
name="harness_${tag}_${os}_${arch}"
if [ -f "$work/release/$name.tar.gz" ]; then
  if ! tar -xzf "$work/release/$name.tar.gz" -C "$work"; then
    bad "$name.tar.gz does not unpack"
  elif ! got=$("$work/$name/bin/harness" version 2>&1) || [ "$got" != "$tag" ]; then
    bad "the binary of $name.tar.gz says \"$got\", want $tag"
  else
    log "verify: the $os/$arch binary says $got"
  fi
fi

for t in "$tag" "$tag-go"; do
  if ! docker buildx imagetools inspect --raw "$image:$t" > "$work/index.json"; then
    bad "the image $image:$t cannot be read"
    continue
  fi
  missing=
  for a in amd64 arm64; do
    jq -e --arg a "$a" 'any(.manifests[]?; .platform.os == "linux" and .platform.architecture == $a)' \
      "$work/index.json" >/dev/null || missing="$missing $a"
  done
  if [ -n "$missing" ]; then bad "the image $image:$t lacks$missing"; else log "verify: the image $image:$t exists for amd64 and arm64"; fi
done

[ "$problems" -eq 0 ] || die "verify: $problems problem(s) with $tag: rerun the image workflow of the tag to complete it (docs/releases.md)"
log "verify: $tag is complete: $SERVER_URL/$REPO/releases/tag/$tag"
