#!/bin/sh
# Creates a least-privilege role and user for the FileHatch search index
# (filehatch-search-v1) plus an index template. Idempotent; runs from search-init.
# Credentials come from the environment and are never printed.
set -eu
ES=http://search-es:9200
: "${ELASTIC_PASSWORD:?ELASTIC_PASSWORD is required}"
: "${APP_USER:?APP_USER is required}"
: "${APP_PASSWORD:?APP_PASSWORD is required}"
for v in "$ELASTIC_PASSWORD" "$APP_PASSWORD" "$APP_USER"; do
  case "$v" in
    *[!A-Za-z0-9._~-]*) echo "search credentials may only contain A-Z a-z 0-9 . _ ~ -" >&2; exit 1 ;;
  esac
done
[ "${#APP_PASSWORD}" -ge 12 ] || { echo "FH_SEARCH_PASSWORD must be at least 12 characters" >&2; exit 1; }

i=0
until curl --silent --fail -o /dev/null -u "elastic:$ELASTIC_PASSWORD" "$ES/_security/_authenticate"; do
  i=$((i + 1)); [ "$i" -le 60 ] || { echo "search-es not ready" >&2; exit 1; }
  sleep 3
done

req() {
  curl --fail --silent --show-error -o /dev/null -u "elastic:$ELASTIC_PASSWORD" \
    -X"$1" -H 'Content-Type: application/json' --data-binary "$3" "$ES/$2"
}

req PUT _index_template/filehatch-search '@/init/template.json'
req PUT _security/role/filehatch_search '{"indices":[{"names":["filehatch-search-v1"],"privileges":["create_index","read","write","maintenance","view_index_metadata"]}]}'
req PUT "_security/user/$APP_USER" "{\"password\":\"$APP_PASSWORD\",\"roles\":[\"filehatch_search\"]}"
echo "search role and user ready: $APP_USER"
