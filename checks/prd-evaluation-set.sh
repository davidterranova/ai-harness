#!/bin/sh
# Checks that docs/prd.md gives one answer to "which items does the
# evaluation set start with?": the two M0 items.
#
# Usage, from the repository root:
#   sh checks/prd-evaluation-set.sh [git-revision]
# Without an argument it reads the working-tree file docs/prd.md. With a
# revision it reads the file as stored there (git show <revision>:docs/prd.md).
#
# Checks, numbered as the checklist of the diagnosis (the second item of that
# checklist is not checked: naming the M0 items in the requirement is optional):
#   (i)   the row PRD-LRN-03 does not say the set starts with the M5 pilot items
#   (iii) the M0 row still says both M0 items are kept as the first reference items
#
# Exit status: 0 all checks pass; 1 a check fails (every failure is printed,
# the first line begins "FAIL (i)" when check (i) fails); 2 the input could not
# be read or a row is missing or ambiguous.

set -u

rev=${1-}

if [ -n "$rev" ]; then
    prd=$(git show "$rev:docs/prd.md") || {
        echo "ERROR: cannot read docs/prd.md at revision $rev" >&2
        exit 2
    }
else
    [ -r docs/prd.md ] || {
        echo "ERROR: docs/prd.md not found; run from the repository root" >&2
        exit 2
    }
    prd=$(cat docs/prd.md)
fi

# row <pattern>: print the one table row whose first column matches the pattern.
row() {
    found=$(printf '%s\n' "$prd" | grep -E -e "$1")
    count=$(printf '%s\n' "$found" | grep -c .)
    if [ "$count" -ne 1 ]; then
        echo "ERROR: expected one row matching '$1' in docs/prd.md, found $count" >&2
        exit 2
    fi
    printf '%s\n' "$found"
}

lrn_row=$(row '^\| `PRD-LRN-03` \|') || exit 2
m0_row=$(row '^\| `M0` \|') || exit 2

status=0

# (i) The set must not be said to start with the M5 pilot items.
m5_first='(start|starts|begin|begins|open|opens) with the two pilot items of `?M5'
if printf '%s\n' "$lrn_row" | grep -E -q -e "$m5_first"; then
    echo "FAIL (i): PRD-LRN-03 says the evaluation set starts with the M5 pilot items"
    status=1
else
    echo "PASS (i): PRD-LRN-03 does not say the evaluation set starts with the M5 pilot items"
fi

# (iii) The M0 row must still name the two M0 items as the first reference items.
if printf '%s\n' "$m0_row" | grep -q -F -e 'FT-001' &&
    printf '%s\n' "$m0_row" | grep -q -F -e 'BG-001' &&
    printf '%s\n' "$m0_row" | grep -q -F -e 'kept as the first reference items'; then
    echo "PASS (iii): the M0 row names both M0 items and keeps them as the first reference items"
else
    echo "FAIL (iii): the M0 row no longer names both M0 items kept as the first reference items"
    status=1
fi

exit "$status"
