#!/bin/sh
# Pulls the base images of the runner image, so that image/size-check.sh can check what a pull
# request adds to each image (#508). The image workflow runs it as the first step after the
# checkout, before any file of the branch runs, because it is the only step of a pull request run
# that may see a secret (PACKAGES_READ_TOKEN). It lives under .gitea/ so that an agent's change to it
# reaches the branch only through /ai apply-ci (D13).
#   sh .gitea/scripts/pull-base.sh <target>=<tag> ...            e.g. base=main go=main-go
#   sh .gitea/scripts/pull-base.sh release-configs               removes the temporary DOCKER_CONFIGs
#   sh .gitea/scripts/pull-base.sh cleanup [<target>=<tag> ...]  removes this run's base tags too
# Environment: IMAGE (the repository of the image), LOCAL (this run's local tag), ARCH, SIZE_BASES
# (the results file), and for the pull GITHUB_EVENT_NAME, GITHUB_BASE_REF, REGISTRY_USER and the
# optional PACKAGES_READ_TOKEN (read:package only).
#
# For each target it writes one line to SIZE_BASES, which image/size-check.sh reads:
#   <target> ok <local-ref> <remote-ref>     the base, pulled by digest and tagged <local-ref>
#   <target> skip <reason...>                no base: the size check applies the ceiling only
# Only a pull request to main pulls anything; any other event writes skip lines and runs no docker
# command. The digest of the ARCH manifest of <IMAGE>:<tag> is read anonymously first, with a new,
# empty DOCKER_CONFIG (no login the runner holds is used), then, when that fails and
# PACKAGES_READ_TOKEN is set, with a second DOCKER_CONFIG logged in with the token on standard input.
# Each DOCKER_CONFIG is logged out and removed as soon as its pulls end, and on exit or signal. When
# the step is killed (its timeout) the trap may not run: the workflow's next step, before any file of
# the branch runs, calls release-configs, which removes what the killed step left.
#
# The base is tagged <LOCAL>-<tag> (this run's own reference), never <IMAGE>:<tag>, so the runner's
# local :main tags never move (F11). The digest reference <IMAGE>@<digest> stays until cleanup, which
# runs after the size check: with Docker's containerd image store, removing a digest reference also
# removes every tag on that digest, the run's own base tag and the runner's :main included. A pull
# that created the digest reference writes it to <SIZE_BASES>.created, and cleanup removes it, by
# name, only when no tag points to its image any more (the runner's :main, another run's base tag).
# Nothing is removed by image ID or with -f, and nothing is pruned, so an image another tag or run
# still references stays. A pull or login failure is a skip line and exit 0; only a usage error
# exits non-zero.
set -u

usage() { echo "pull-base: $*" >&2; echo "usage: pull-base.sh <target>=<tag> ... | release-configs | cleanup [<target>=<tag> ...]" >&2; exit 2; }

mode=pull
case "${1:-}" in
  cleanup|release-configs) mode=$1; shift ;;
esac
[ -n "${IMAGE:-}" ] || usage "IMAGE is not set"
[ -n "${LOCAL:-}" ] || usage "LOCAL is not set"
[ -n "${SIZE_BASES:-}" ] || usage "SIZE_BASES is not set"
registry=${IMAGE%%/*}

# release_config <dir>: logs the directory's login out (a credential helper may hold it) and removes it.
release_config() {
  [ -d "$1" ] || return 0
  DOCKER_CONFIG=$1 docker logout "$registry" >/dev/null 2>&1 || true
  rm -rf "$1"
}

# release_configs: removes every temporary DOCKER_CONFIG a pull of this run left behind.
release_configs() {
  for d in "$SIZE_BASES".docker.*; do
    [ -d "$d" ] || continue
    echo "pull-base: removing the leftover DOCKER_CONFIG $d"
    release_config "$d"
  done
}

if [ "$mode" = release-configs ]; then
  [ $# -eq 0 ] || usage "release-configs takes no argument"
  release_configs
  exit 0
fi

if [ "$mode" = cleanup ]; then
  [ $# -gt 0 ] || set -- base=main go=main-go
  for spec in "$@"; do
    ref="$LOCAL-${spec#*=}"
    if docker image inspect "$ref" >/dev/null 2>&1; then
      docker rmi "$ref" >/dev/null || echo "pull-base: could not remove $ref (ignored)" >&2
    fi
  done
  # The digest references this run's pull created, once the run's tags are gone. One that a tag
  # still points to stays: removing it would remove that tag too (containerd image store).
  if [ -f "$SIZE_BASES.created" ]; then
    while read -r ref; do
      [ -n "$ref" ] || continue
      tags=$(docker image inspect --format '{{len .RepoTags}}' "$ref" 2>/dev/null) || continue
      if [ "$tags" != 0 ]; then
        echo "pull-base: kept $ref, which $tags tag(s) still point to"
        continue
      fi
      docker rmi "$ref" >/dev/null || echo "pull-base: could not remove $ref (ignored)" >&2
    done < "$SIZE_BASES.created"
    rm -f "$SIZE_BASES.created"
  fi
  release_configs
  exit 0
fi

[ $# -gt 0 ] || usage "no target"
[ -n "${ARCH:-}" ] || usage "ARCH is not set"
for spec in "$@"; do
  case "$spec" in
    =*|*=|*=*=*) usage "bad argument '$spec', want <target>=<tag>" ;;
    *=*) ;;
    *) usage "bad argument '$spec', want <target>=<tag>" ;;
  esac
done

: > "$SIZE_BASES" || usage "cannot write $SIZE_BASES"
: > "$SIZE_BASES.created" || usage "cannot write $SIZE_BASES.created"
result() { printf '%s\n' "$*" >> "$SIZE_BASES"; }

event=${GITHUB_EVENT_NAME:-}
base_ref=${GITHUB_BASE_REF:-}
gate=""
if [ "$event" != pull_request ]; then
  gate="the growth is checked on pull requests to main only, and this is a '${event:-unknown}' event"
elif [ "$base_ref" != main ]; then
  gate="the growth is checked on pull requests to main only, and this one's base branch is '${base_ref:-unknown}'"
fi
if [ -n "$gate" ]; then
  for spec in "$@"; do result "${spec%%=*} skip $gate"; done
  echo "pull-base: no pull: $gate"
  exit 0
fi

configs=""
trap 'for d in $configs; do release_config "$d"; done' EXIT
trap 'exit 130' INT TERM HUP

# new_config: sets cfg to a new, empty DOCKER_CONFIG directory, removed on exit. Not run in a
# command substitution, so that the trap knows the directory.
new_config() {
  cfg=$(mktemp -d "$SIZE_BASES.docker.XXXXXX") || return 1
  configs="$configs $cfg"
  printf '{}\n' > "$cfg/config.json"
}

# resolve <config> <ref>: prints the digest of the ARCH manifest of <ref>. Status 1 when <ref>
# cannot be read, 3 when it lists no ARCH manifest.
resolve() {
  r_json=$(DOCKER_CONFIG=$1 docker manifest inspect "$2") || return 1
  r_digest=$(printf '%s' "$r_json" | tr -d ' \t\r\n' | tr '{' '\n' | awk -v arch="$ARCH" '
    match($0, /"digest":"[^"]*"/) { d = substr($0, RSTART + 10, RLENGTH - 11) }
    index($0, "\"architecture\":\"" arch "\"") { print d; exit }')
  case "$r_digest" in
    sha256:*[!0-9a-f]*|sha256:) return 1 ;;
    sha256:*) printf '%s\n' "$r_digest" ;;
    *) return 3 ;;
  esac
}

# pull_tag <config> <digest> <local-ref>: pulls <IMAGE>@<digest> and tags it <local-ref>. When the
# digest reference is gone before the tag (another run's cleanup removed it), it pulls again, up to
# 3 attempts. When this run's pull created the digest reference, it writes it to <SIZE_BASES>.created
# for cleanup: removing it now would remove <local-ref> with it (containerd image store).
pull_tag() {
  p_ref="$IMAGE@$2"
  p_try=0
  while [ "$p_try" -lt 3 ]; do
    p_try=$((p_try + 1))
    p_created=yes
    docker image inspect "$p_ref" >/dev/null 2>&1 && p_created=no
    DOCKER_CONFIG=$1 docker pull --quiet "$p_ref" >/dev/null || return 1
    if docker tag "$p_ref" "$3"; then
      [ "$p_created" = no ] || printf '%s\n' "$p_ref" >> "$SIZE_BASES.created"
      return 0
    fi
    echo "pull-base: $p_ref was gone before it was tagged, pulling again" >&2
  done
  return 1
}

# attempt <config> <target> <tag>: resolves and pulls the base with that config. Status 0 when
# pulled (its result written), 3 when the tag has no ARCH manifest, 1 otherwise.
attempt() {
  a_digest=$(resolve "$1" "$IMAGE:$3")
  a_status=$?
  [ "$a_status" -eq 0 ] || return "$a_status"
  pull_tag "$1" "$a_digest" "$LOCAL-$3" || return 1
  result "$2 ok $LOCAL-$3 $IMAGE:$3@$a_digest"
  echo "pull-base: $2: pulled $IMAGE:$3@$a_digest as $LOCAL-$3"
}

skip() {
  result "$1 skip $2"
  echo "pull-base: $1: growth not checked: $2"
}

for spec in "$@"; do
  target=${spec%%=*}
  tag=${spec#*=}
  ref="$IMAGE:$tag"
  if ! new_config; then skip "$target" "cannot create a temporary DOCKER_CONFIG"; continue; fi
  attempt "$cfg" "$target" "$tag"
  status=$?
  release_config "$cfg"
  case $status in
    0) continue ;;
    3) skip "$target" "no base image for $ARCH in $ref"; continue ;;
  esac
  if [ -z "${PACKAGES_READ_TOKEN:-}" ]; then
    skip "$target" "the anonymous pull of $ref failed and PACKAGES_READ_TOKEN is not set"
    continue
  fi
  if ! new_config; then skip "$target" "cannot create a temporary DOCKER_CONFIG"; continue; fi
  if ! printf '%s' "$PACKAGES_READ_TOKEN" | DOCKER_CONFIG=$cfg docker login "$registry" -u "${REGISTRY_USER:-ai-bot}" --password-stdin >/dev/null 2>&1; then
    release_config "$cfg"
    skip "$target" "the anonymous pull of $ref failed and the read-only token was refused"
    continue
  fi
  attempt "$cfg" "$target" "$tag"
  status=$?
  release_config "$cfg"
  case $status in
    0) ;;
    3) skip "$target" "no base image for $ARCH in $ref" ;;
    *) skip "$target" "cannot pull $ref, anonymously or with the read-only token" ;;
  esac
done
exit 0
