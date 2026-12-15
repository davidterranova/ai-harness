#!/bin/sh
# publish.sh TAG NOTES DIR creates the Gitea release for TAG, with NOTES as its description, and
# attaches every file of DIR: the archives, the checksum file and install.sh. A rerun completes the
# existing release instead of making a second: it rewrites the description and replaces assets of
# the same name. Needs API_URL, REPO, TOKEN and SERVER_URL; call it only once everything is built.
set -eu
. "$(dirname "$0")/lib.sh"

tag=${1:?usage: publish.sh TAG NOTES DIR}
notes=${2:?usage: publish.sh TAG NOTES DIR}
dir=${3:?usage: publish.sh TAG NOTES DIR}

payload=$(mktemp)
jq -n --arg tag "$tag" --rawfile body "$notes" \
  '{tag_name: $tag, name: $tag, body: $body, draft: false, prerelease: false}' > "$payload"

api GET "/releases/tags/$tag"
case "$STATUS" in
  200)
    id=$(jq -r .id "$BODY")
    log "release $tag exists (#$id): completing it"
    api PATCH "/releases/$id" -H 'Content-Type: application/json' --data-binary "@$payload"
    [ "$STATUS" = 200 ] || api_fail "update release $tag"
    ;;
  404)
    api POST /releases -H 'Content-Type: application/json' --data-binary "@$payload"
    [ "$STATUS" = 201 ] || api_fail "create release $tag"
    id=$(jq -r .id "$BODY")
    log "created release $tag (#$id)"
    ;;
  *) api_fail "look up release $tag" ;;
esac

api GET "/releases/$id/assets"
[ "$STATUS" = 200 ] || api_fail "list assets of release $tag"
existing=$(cat "$BODY")

for file in "$dir"/*; do
  name=$(basename "$file")
  for old in $(printf '%s' "$existing" | jq -r --arg n "$name" '.[] | select(.name == $n) | .id'); do
    api DELETE "/releases/$id/assets/$old"
    [ "$STATUS" = 204 ] || api_fail "remove the old asset $name"
  done
  api POST "/releases/$id/assets?name=$name" -F "attachment=@$file"
  [ "$STATUS" = 201 ] || api_fail "upload $name"
  log "uploaded $name"
done

log "published $SERVER_URL/$REPO/releases/tag/$tag"
