#!/bin/sh
# Checks the size of runner images against image/size-budgets.
#   sh image/size-check.sh <target>=<image> ...      e.g. base=harness-runner:build go=harness-runner:build-go
# The size is the uncompressed size, the sum of `docker history --human=false --format '{{.Size}}'`.
# The architecture is the image's own, so one budget never covers the other. It prints the size and
# the budget of every image, passing or not, checks them all, and exits 1 when one is over its
# budget, has none, or cannot be measured. SIZE_BUDGETS overrides the budget file, for tests.
set -u

budgets=${SIZE_BUDGETS:-$(dirname "$0")/size-budgets}
[ $# -gt 0 ] || { echo "usage: size-check.sh <target>=<image> ..." >&2; exit 2; }
[ -r "$budgets" ] || { echo "size-check: cannot read the budgets file $budgets" >&2; exit 1; }

status=0
for spec in "$@"; do
  target=${spec%%=*}
  image=${spec#*=}
  if [ "$target" = "$spec" ] || [ -z "$target" ] || [ -z "$image" ]; then
    echo "size-check: bad argument '$spec', want <target>=<image>" >&2
    status=1
    continue
  fi
  if ! arch=$(docker image inspect --format '{{.Architecture}}' "$image") || [ -z "$arch" ]; then
    echo "size-check: cannot inspect $image ($target)" >&2
    status=1
    continue
  fi
  if ! sizes=$(docker history --human=false --format '{{.Size}}' "$image"); then
    echo "size-check: cannot read the history of $image ($target/$arch)" >&2
    status=1
    continue
  fi
  size=$(printf '%s\n' "$sizes" | awk '{ s += $1 } END { printf "%.0f", s }')
  budget=$(awk -v key="$target/$arch" '$1 == key { print $2; exit }' "$budgets")
  if [ -z "$budget" ]; then
    echo "size-check: $target/$arch is $size bytes and has no budget: add a line '$target/$arch <bytes>' to $budgets" >&2
    status=1
    continue
  fi
  case "$budget" in
    *[!0-9]*) echo "size-check: the budget of $target/$arch in $budgets is not a number of bytes: $budget" >&2; status=1; continue ;;
  esac
  if [ "$size" -gt "$budget" ]; then
    echo "size-check: $target/$arch is $size bytes, over its budget of $budget bytes: shrink the image, or raise the budget in $budgets if the increase is deliberate" >&2
    status=1
  else
    echo "size-check: $target/$arch is $size bytes, within its budget of $budget bytes"
  fi
done
exit $status
