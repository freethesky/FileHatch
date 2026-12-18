#!/bin/sh
# Generates the Prometheus web config (bcrypt basic auth) and the healthcheck
# header file from FH_PROMETHEUS_USER / FH_PROMETHEUS_PASSWORD. Runs from
# prometheus-auth-init before Prometheus starts; rerunning replaces both files.
# The password is passed to htpasswd on stdin and is never printed.
set -eu
OUT=/auth
: "${PROM_USER:?FH_PROMETHEUS_USER is required}"
: "${PROM_PASSWORD:?FH_PROMETHEUS_PASSWORD is required}"
for v in "$PROM_USER" "$PROM_PASSWORD"; do
  case "$v" in
    *[!A-Za-z0-9._~-]*) echo "Prometheus credentials may only contain A-Z a-z 0-9 . _ ~ -" >&2; exit 1 ;;
  esac
done
[ "${#PROM_PASSWORD}" -ge 12 ] || { echo "FH_PROMETHEUS_PASSWORD must be at least 12 characters" >&2; exit 1; }

umask 077
hash=$(printf '%s' "$PROM_PASSWORD" | htpasswd -niBC 10 "$PROM_USER" 2>/dev/null | sed -n '1s/^[^:]*://p')
case "$hash" in
  '$2'*) ;;
  *) echo "bcrypt hash generation failed" >&2; exit 1 ;;
esac

# Write to new files, set mode and owner (Prometheus runs as uid 65534), then
# rename over the old ones so a rerun works without CAP_DAC_OVERRIDE.
printf 'basic_auth_users:\n  %s: %s\n' "$PROM_USER" "$hash" > "$OUT/web.yml.new"
printf 'Authorization: Basic %s\n' "$(printf '%s:%s' "$PROM_USER" "$PROM_PASSWORD" | base64 | tr -d '\n')" > "$OUT/health.header.new"
for f in web.yml health.header; do
  chmod 0440 "$OUT/$f.new"
  chown 65534:65534 "$OUT/$f.new"
  mv -f "$OUT/$f.new" "$OUT/$f"
done
echo "prometheus web auth ready for user $PROM_USER"
