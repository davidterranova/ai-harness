#!/bin/sh
# upload.sh TAG DIR puts every file of DIR (the archives, the checksum file and install.sh) in the
# generic package registry, at $SERVER_URL/api/packages/<owner>/generic/harness/TAG/<file>. The
# owner is PACKAGE_OWNER (default ai-bot, like the runner image). The registry answers 409 for a
# file that exists, so each file is removed first: a rerun leaves one copy of each file, the one it
# built. Needs SERVER_URL and TOKEN (the PACKAGES_TOKEN of ai-bot, write:package); call it only
# once everything is built.
set -eu
. "$(dirname "$0")/lib.sh"

tag=${1:?usage: upload.sh TAG DIR}
dir=${2:?usage: upload.sh TAG DIR}
base="$SERVER_URL/api/packages/${PACKAGE_OWNER:-ai-bot}/generic/harness/$tag"

for file in "$dir"/*; do
  name=$(basename "$file")
  call DELETE "$base/$name"
  case "$STATUS" in
    204) log "removed the old $name from the package" ;;
    404) ;;
    *) die "remove the old $name from the package: HTTP $STATUS: $(cat "$BODY")" ;;
  esac
  call PUT "$base/$name" -T "$file"
  case "$STATUS" in
    200|201) log "uploaded $name to the package" ;;
    *) die "upload $name to the package: HTTP $STATUS: $(cat "$BODY")" ;;
  esac
done

log "published the package $SERVER_URL/${PACKAGE_OWNER:-ai-bot}/-/packages/generic/harness/$tag"
