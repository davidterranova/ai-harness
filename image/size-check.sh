#!/bin/sh
# Checks the size of runner images against image/size-budgets, in two checks:
#   - the ceiling, always: an image over the ceiling of its target and architecture fails;
#   - the growth, when SIZE_BASES names the results file of .gitea/scripts/pull-base.sh (the image
#     workflow, on a pull request to main): an image that grew by more than the growth limit over
#     its base image (:main or :main-go, pulled under this run's own tag) fails.
#   sh image/size-check.sh <target>=<image> ...      e.g. base=harness-runner:build go=harness-runner:build-go
# The size is the uncompressed size, the sum of `docker history --human=false --format '{{.Size}}'`;
# a base image is measured the same way. The architecture is the image's own, so one ceiling never
# covers the other. Each line of SIZE_BASES is "<target> ok <local-ref> <remote-ref>" or
# "<target> skip <reason...>". Without SIZE_BASES (`make size`), only the ceilings are checked.
# It prints every image, passing or not, checks them all, and exits 1 when one fails a check, has no
# ceiling, or cannot be measured. It reads only local images: no credential, no network.
# SIZE_BUDGETS overrides the budget file, for tests.
set -u

budgets=${SIZE_BUDGETS:-$(dirname "$0")/size-budgets}
bases=${SIZE_BASES:-}
[ $# -gt 0 ] || { echo "usage: size-check.sh <target>=<image> ..." >&2; exit 2; }
[ -r "$budgets" ] || { echo "size-check: cannot read the budgets file $budgets" >&2; exit 1; }

limit=$(awk '$1 == "growth" { v = v (n++ ? ", " : "") $2 } END { print (n ? v : "none") }' "$budgets")
case "$limit" in
  ""|*[!0-9]*) echo "size-check: $budgets needs exactly one line 'growth <bytes>', the growth limit of a change, as a number of bytes; found: $limit" >&2; exit 1 ;;
esac

# measure <image>: prints "<arch> <size>"; fails when the image cannot be inspected (status 1) or
# measured (status 2, having printed its architecture alone).
measure() {
  m_arch=$(docker image inspect --format '{{.Architecture}}' "$1") && [ -n "$m_arch" ] || return 1
  m_sizes=$(docker history --human=false --format '{{.Size}}' "$1") || { printf '%s\n' "$m_arch"; return 2; }
  printf '%s %s\n' "$m_arch" "$(printf '%s\n' "$m_sizes" | awk '{ s += $1 } END { printf "%.0f", s }')"
}

# growth <target> <arch> <size>: checks the growth of a measured image against its base, from SIZE_BASES.
growth() {
  key="$1/$2"
  if [ -z "$bases" ]; then
    echo "size-check: $key: growth not checked: it is checked on pull requests to main only (no SIZE_BASES)"
    return 0
  fi
  line=$(awk -v t="$1" '$1 == t { print; exit }' "$bases" 2>/dev/null)
  if [ -z "$line" ]; then
    echo "size-check: $key: growth not checked: the base image step left no result"
    return 0
  fi
  kind=$(printf '%s\n' "$line" | awk '{ print $2 }')
  case "$kind" in
    ok) ;;
    skip)
      echo "size-check: $key: growth not checked: $(printf '%s\n' "$line" | sed 's/^[^ ]*  *[^ ]*  *//')"
      return 0 ;;
    *)
      echo "size-check: $key: growth not checked: the base image step left an unreadable result: $line"
      return 0 ;;
  esac
  local_ref=$(printf '%s\n' "$line" | awk '{ print $3 }')
  remote_ref=$(printf '%s\n' "$line" | awk '{ print $4 }')
  if ! base=$(measure "$local_ref"); then
    echo "size-check: $key: growth not checked: cannot measure the base image $remote_ref ($local_ref)"
    return 0
  fi
  base_arch=${base% *}
  base_size=${base#* }
  if [ "$base_arch" != "$2" ]; then
    echo "size-check: $key: growth not checked: the base image $remote_ref is $base_arch, not $2"
    return 0
  fi
  grown=$(($3 - base_size))
  if [ "$grown" -gt "$limit" ]; then
    echo "size-check: this change grew $key by $grown bytes, over the growth limit of $limit bytes: the image is $3 bytes, its base image $remote_ref is $base_size bytes. Shrink the change; if the growth is deliberate, raise 'growth' in $budgets, with the reason in a comment" >&2
    return 1
  fi
  echo "size-check: $key grew by $grown bytes, within the growth limit of $limit bytes: the image is $3 bytes, its base image $remote_ref is $base_size bytes"
}

status=0
for spec in "$@"; do
  target=${spec%%=*}
  image=${spec#*=}
  if [ "$target" = "$spec" ] || [ -z "$target" ] || [ -z "$image" ]; then
    echo "size-check: bad argument '$spec', want <target>=<image>" >&2
    status=1
    continue
  fi
  measured=$(measure "$image")
  case $? in
    0) ;;
    2) echo "size-check: cannot read the history of $image ($target/$measured)" >&2; status=1; continue ;;
    *) echo "size-check: cannot inspect $image ($target)" >&2; status=1; continue ;;
  esac
  arch=${measured% *}
  size=${measured#* }
  ceiling=$(awk -v key="$target/$arch" '$1 == key { print $2; exit }' "$budgets")
  if [ -z "$ceiling" ]; then
    echo "size-check: $target/$arch is $size bytes and has no ceiling: add a line '$target/$arch <bytes>' to $budgets" >&2
    status=1
    continue
  fi
  case "$ceiling" in
    *[!0-9]*) echo "size-check: the ceiling of $target/$arch in $budgets is not a number of bytes: $ceiling" >&2; status=1; continue ;;
  esac
  if [ "$size" -gt "$ceiling" ]; then
    echo "size-check: $target/$arch is $size bytes, over its ceiling of $ceiling bytes: the ceiling was reached. Shrink the image; raise the ceiling in $budgets only on purpose, with the reason in a comment" >&2
    status=1
  else
    echo "size-check: $target/$arch is $size bytes, within its ceiling of $ceiling bytes"
  fi
  growth "$target" "$arch" "$size" || status=1
done
exit $status
