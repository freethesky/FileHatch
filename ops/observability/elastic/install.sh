#!/bin/sh
# Bootstraps the security-enabled logs Elasticsearch. Runs from logs-init before
# Logstash and Kibana start; every call is idempotent and safe to rerun.
#  - ILM retention policy and strict index template for request events
#  - Logstash writer role/user (cluster monitor + create_doc/create_index/
#    auto_configure on filehatch-events-* only)
#  - kibana_system password
#  - read-only viewer role/user (read + view_index_metadata on
#    filehatch-events-*, Discover read in the default space)
# Credentials come from the environment, are passed to curl through a netrc
# file and request-body files on a tmpfs (never on a command line), and are
# never printed.
set -eu
ES=http://logs-es:9200
DAYS="${FH_LOG_RETENTION_DAYS:-14}"
case "$DAYS" in
  ''|*[!0-9]*) echo "FH_LOG_RETENTION_DAYS must be a positive integer" >&2; exit 1 ;;
esac
[ "$DAYS" -ge 1 ] || { echo "FH_LOG_RETENTION_DAYS must be >= 1" >&2; exit 1; }

: "${ELASTIC_PASSWORD:?FH_LOGS_ELASTIC_PASSWORD is required}"
: "${WRITER_USER:?FH_LOGS_WRITER_USER is required}"
: "${WRITER_PASSWORD:?FH_LOGS_WRITER_PASSWORD is required}"
: "${KIBANA_PASSWORD:?FH_LOGS_KIBANA_PASSWORD is required}"
: "${READER_USER:?FH_LOGS_READER_USER is required}"
: "${READER_PASSWORD:?FH_LOGS_READER_PASSWORD is required}"
: "${KIBANA_ENCRYPTION_KEY:?FH_KIBANA_ENCRYPTION_KEY is required}"
for v in "$ELASTIC_PASSWORD" "$WRITER_USER" "$WRITER_PASSWORD" "$KIBANA_PASSWORD" "$READER_USER" "$READER_PASSWORD"; do
  case "$v" in
    *[!A-Za-z0-9._~-]*) echo "logs credentials may only contain A-Z a-z 0-9 . _ ~ -" >&2; exit 1 ;;
  esac
done
for v in "$ELASTIC_PASSWORD" "$WRITER_PASSWORD" "$KIBANA_PASSWORD" "$READER_PASSWORD"; do
  [ "${#v}" -ge 12 ] || { echo "FH_LOGS_*_PASSWORD values must be at least 12 characters" >&2; exit 1; }
done
[ "${#KIBANA_ENCRYPTION_KEY}" -ge 32 ] || { echo "FH_KIBANA_ENCRYPTION_KEY must be at least 32 characters" >&2; exit 1; }

umask 077
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
printf 'machine logs-es login elastic password %s\n' "$ELASTIC_PASSWORD" > "$TMP/netrc"

i=0
until curl --silent --fail -o /dev/null --netrc-file "$TMP/netrc" "$ES/_security/_authenticate"; do
  i=$((i + 1)); [ "$i" -le 60 ] || { echo "logs-es not ready or elastic password rejected" >&2; exit 1; }
  sleep 3
done

# req METHOD PATH BODY_FILE
req() {
  curl --fail --silent --show-error -o /dev/null --netrc-file "$TMP/netrc" \
    -X"$1" -H 'Content-Type: application/json' --data-binary "@$3" "$ES/$2"
}

printf '{"policy":{"phases":{"hot":{"actions":{}},"delete":{"min_age":"%sd","actions":{"delete":{}}}}}}' "$DAYS" > "$TMP/ilm.json"
req PUT _ilm/policy/filehatch-events "$TMP/ilm.json"
req PUT _index_template/filehatch-events /init/template.json

printf '%s' '{"cluster":["monitor"],"indices":[{"names":["filehatch-events-*"],"privileges":["create_doc","create_index","auto_configure"]}]}' > "$TMP/writer-role.json"
req PUT _security/role/filehatch_logs_writer "$TMP/writer-role.json"
printf '{"password":"%s","roles":["filehatch_logs_writer"]}' "$WRITER_PASSWORD" > "$TMP/writer-user.json"
req PUT "_security/user/$WRITER_USER" "$TMP/writer-user.json"

printf '{"password":"%s"}' "$KIBANA_PASSWORD" > "$TMP/kibana-system.json"
req POST _security/user/kibana_system/_password "$TMP/kibana-system.json"

printf '%s' '{"indices":[{"names":["filehatch-events-*"],"privileges":["read","view_index_metadata"]}],"applications":[{"application":"kibana-.kibana","privileges":["feature_discover.read"],"resources":["space:default"]}]}' > "$TMP/reader-role.json"
req PUT _security/role/filehatch_logs_viewer "$TMP/reader-role.json"
printf '{"password":"%s","roles":["filehatch_logs_viewer"]}' "$READER_PASSWORD" > "$TMP/reader-user.json"
req PUT "_security/user/$READER_USER" "$TMP/reader-user.json"

echo "request event retention: ${DAYS} days"
echo "logs security ready: writer=$WRITER_USER viewer=$READER_USER kibana_system"
