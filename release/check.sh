#!/bin/sh
# check.sh TAG stops a release whose tag differs from version.Version at the tagged commit, so a
# tag pushed by hand on the wrong commit publishes nothing.
set -eu
. "$(dirname "$0")/lib.sh"

tag=${1:?usage: check.sh TAG}
version=$(current_version)
[ "$tag" = "$version" ] || die "tag $tag differs from Version $version at this commit: nothing published"
log "tag $tag matches Version"
