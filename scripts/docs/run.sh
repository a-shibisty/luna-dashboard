#!/usr/bin/env bash
# The guides' screenshots in one run: builds luna-dashboard and the services
# it shows from the sources next to it, starts them on empty databases,
# runs screenshots.mjs (every language, both themes) and stops them.
#
#   scripts/docs/run.sh [language...]
#
# Needs: go, node (npm install in scripts/docs), Google Chrome, and a
# PostgreSQL it may create and drop databases *_docs in:
#   PG=postgres://postgres@127.0.0.1:5432   (the default)
# Linux, macOS, WSL or Git Bash. The Go workspace of the Luna root is used
# as it is (GOWORK, if you keep it elsewhere).
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
dash="$(cd "$here/../.." && pwd)"
luna="$(cd "$dash/.." && pwd)"
PG="${PG:-postgres://postgres@127.0.0.1:5432}"
work="$(mktemp -d)"
services="dashboard scripts vault forms files pages"
base=18080
pids=()
stop() { for p in "${pids[@]:-}"; do kill "$p" 2>/dev/null || true; done; }
trap stop EXIT

for s in $services; do
  psql "$PG/postgres" -Atq -c "drop database if exists ${s}_docs" -c "create database ${s}_docs" >/dev/null
  (cd "$luna/luna-$s" && go build -o "$work/luna-$s" .)
done
tok() { head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n'; }
T=$(tok); DT=$(tok); ST=$(tok); XT=$(tok)
MK=$(head -c 32 /dev/urandom | base64)
dsn() { echo "$PG/$1_docs?sslmode=disable"; }
url() { echo "http://127.0.0.1:$((base + $1))"; }
D=$(url 0); P=$(url 2); F=$(url 3); FO=$(url 4); S=$(url 6); V=$(url 7)
run() { local name=$1; shift; (cd "$work" && exec env APP_ENV=local LOG_LEVEL=info DB_DRIVER=postgres DB_MIGRATE=true APP_NAME="luna-$name" DATABASE_DSN="$(dsn "$name")" "$@" "./luna-$name" >"$work/$name.log" 2>&1) & pids+=($!); }
run vault HTTP_ADDR="${V#http://}" VAULT_DASHBOARD_TOKEN="$DT" VAULT_SERVICE_TOKENS="scripts:$ST" VAULT_MASTER_KEYS="v1:$MK" VAULT_KDF_MEMORY=8192 VAULT_KDF_TIME=1 VAULT_KDF_THREADS=1
run scripts HTTP_ADDR="${S#http://}" SCRIPTS_TOKENS="$XT" SCRIPTS_JOBS_TARGET_TOKEN="$(tok)" SCRIPTS_PUBLIC_URL=https://hooks.example.com LUNA_VAULT_URL="$V" LUNA_VAULT_TOKEN="$ST" LUNA_FORMS_URL="$FO" LUNA_FORMS_TOKEN="$T"
run forms APP_URL="$FO" HTTP_ADDR="${FO#http://}" FORMS_PUBLIC_URL="$FO" LUNA_DASHBOARD_URL="$D" LUNA_DASHBOARD_TOKEN="$T"
run files APP_URL="$F" HTTP_ADDR="${F#http://}" LUNA_DASHBOARD_URL="$D" LUNA_DASHBOARD_TOKEN="$T" FILES_STORAGE=disk FILES_DISK_ROOT="$work/blobs" FILES_DISK_URL="$F/blobs" FILES_DISK_SECRET="$(tok)"
run pages APP_URL="$P" HTTP_ADDR="${P#http://}" LUNA_DASHBOARD_URL="$D" LUNA_DASHBOARD_TOKEN="$T"
run dashboard APP_URL="$D" HTTP_ADDR="${D#http://}" LUNA_SERVICE_TOKENS="$T" LUNA_SCRIPTS_URL="$S" LUNA_SCRIPTS_TOKEN="$XT" LUNA_VAULT_URL="$V" LUNA_VAULT_TOKEN="$DT" \
  LUNA_FILES_URL="$F" LUNA_FILES_TOKEN="$T" LUNA_PAGES_URL="$P" LUNA_PAGES_TOKEN="$T" LUNA_FORMS_URL="$FO" LUNA_FORMS_TOKEN="$T"

ok=0
for _ in $(seq 1 120); do
  ok=1
  for u in "$D" "$P" "$F" "$FO" "$S" "$V"; do curl -sf --noproxy 127.0.0.1 "$u/healthz" >/dev/null || ok=0; done
  [ "$ok" = 1 ] && break
  sleep 0.5
done
if [ "$ok" != 1 ]; then echo "run.sh: the services did not start; their logs are in $work" >&2; tail -n 3 "$work"/*.log >&2; exit 1; fi

cd "$here"
LUNA_DASHBOARD_URL="$D" LUNA_PAGES_URL="$P" LUNA_FILES_URL="$F" LUNA_FORMS_URL="$FO" LUNA_SERVICE_TOKEN="$T" node screenshots.mjs "$@"
if grep -il "level=ERROR\|panic" "$work"/*.log >/dev/null 2>&1; then echo "run.sh: errors in the services' logs, see $work" >&2; exit 1; fi
rm -rf "$work"
