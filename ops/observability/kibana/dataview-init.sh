#!/bin/sh
# Creates (or overwrites) the filehatch-events-* data view through the Kibana
# API so the read-only viewer can open Discover without creating one. Runs from
# kibana-init after Kibana is healthy; idempotent. Credentials go through a
# netrc file on a tmpfs and are never printed.
set -eu
KB=http://kibana:5601
: "${ELASTIC_PASSWORD:?FH_LOGS_ELASTIC_PASSWORD is required}"
case "$ELASTIC_PASSWORD" in
  *[!A-Za-z0-9._~-]*) echo "logs credentials may only contain A-Z a-z 0-9 . _ ~ -" >&2; exit 1 ;;
esac
umask 077
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
printf 'machine kibana login elastic password %s\n' "$ELASTIC_PASSWORD" > "$TMP/netrc"

i=0
until curl --silent --fail -o "$TMP/status.json" --netrc-file "$TMP/netrc" "$KB/api/status" \
    && grep -q '"overall":{"level":"available"' "$TMP/status.json"; do
  i=$((i + 1)); [ "$i" -le 100 ] || { echo "kibana not available" >&2; exit 1; }
  sleep 3
done

printf '%s' '{"override":true,"data_view":{"id":"filehatch-events","name":"FileHatch 요청 이벤트","title":"filehatch-events-*","timeFieldName":"@timestamp"}}' > "$TMP/dataview.json"
curl --fail --silent --show-error -o /dev/null --netrc-file "$TMP/netrc" \
  -XPOST -H 'kbn-xsrf: filehatch' -H 'Content-Type: application/json' \
  --data-binary "@$TMP/dataview.json" "$KB/api/data_views/data_view"

# Make it the default data view so Discover opens it directly.
printf '%s' '{"data_view_id":"filehatch-events","force":true}' > "$TMP/default.json"
curl --fail --silent --show-error -o /dev/null --netrc-file "$TMP/netrc" \
  -XPOST -H 'kbn-xsrf: filehatch' -H 'Content-Type: application/json' \
  --data-binary "@$TMP/default.json" "$KB/api/data_views/default"
echo "kibana data view ready: filehatch-events-*"
