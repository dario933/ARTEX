#!/usr/bin/env bash
# Backup the ARTEX database (and optionally data/ and keys/) with rotation.
#
# Usage:
#   scripts/backup.sh [--with-data] [--with-keys] [--keep N] [--output-dir DIR]
#
#   --with-data    also archive the bind-mounted data/ directory (worker
#                  artifacts, evidence, skills state) as a tar.gz
#   --with-keys    also archive keys/ (jwt.key, secret.key) as a tar.gz; note
#                  that database secrets encrypted at rest need keys/secret.key
#                  (or ARTEX_SECRET_KEY) to decrypt after restore
#   --keep N       number of db dumps to keep (default 14; data/keys archives
#                  rotate to the same count)
#   --output-dir   where to write (default backups/, relative to the repo root)
#
# The database dump runs inside the postgres compose service, so no psql client
# is needed on the host. Restore:
#   gunzip -c backups/artex-db-<ts>.sql.gz | docker compose exec -T postgres \
#     psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."

usage() { sed -n '2,19p' "$0" | sed 's/^# \?//'; }

# Read only POSTGRES_{USER,DB} from .env line by line without sourcing or eval
# (handling optional quotes and Compose $$ escaping).
load_pg_dotenv() {
  local file="$1" line key val
  [ -f "$file" ] || return 0
  while IFS= read -r line || [ -n "$line" ]; do
    line="${line%$'\r'}"
    line="${line#"${line%%[![:space:]]*}"}"
    [ -z "$line" ] && continue
    case "$line" in '#'*) continue ;; esac
    case "$line" in
      export[[:space:]]*) line="${line#export}"; line="${line#"${line%%[![:space:]]*}"}" ;;
    esac
    case "$line" in *=*) ;; *) continue ;; esac
    key="${line%%=*}"
    val="${line#*=}"
    case "$val" in
      \"*\") val="${val#\"}"; val="${val%\"}" ;;
      \'*\') val="${val#\'}"; val="${val%\'}" ;;
    esac
    val="${val//\$\$/\$}"
    case "$key" in
      POSTGRES_USER) POSTGRES_USER="$val" ;;
      POSTGRES_DB)   POSTGRES_DB="$val" ;;
    esac
  done < "$file"
}

KEEP=14
OUTPUT_DIR="backups"
WITH_DATA=0
WITH_KEYS=0
while [ $# -gt 0 ]; do
  case "$1" in
    --keep) [ $# -ge 2 ] || { echo "--keep requires a value" >&2; usage >&2; exit 2; }; KEEP="$2"; shift 2 ;;
    --output-dir) [ $# -ge 2 ] || { echo "--output-dir requires a value" >&2; usage >&2; exit 2; }; OUTPUT_DIR="$2"; shift 2 ;;
    --with-data) WITH_DATA=1; shift ;;
    --with-keys) WITH_KEYS=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done
# 0* rejects 0, which would make prune delete the dump this run just wrote, and
# leading zeros, which $((KEEP + 1)) would read as octal.
case "$KEEP" in (*[!0-9]*|''|0*) echo "--keep must be a positive integer" >&2; exit 2 ;; esac

# Compose reads .env for credentials; parse only POSTGRES_USER / POSTGRES_DB safely.
load_pg_dotenv .env
PGUSER_NAME="${POSTGRES_USER:-artex}"
PGDATABASE_NAME="${POSTGRES_DB:-artex}"

mkdir -p "$OUTPUT_DIR"
TS=$(date -u +%Y%m%dT%H%M%SZ)
DB_OUT="$OUTPUT_DIR/artex-db-$TS.sql.gz"
if [ -e "$DB_OUT" ]; then
  echo "refusing to overwrite $DB_OUT" >&2
  exit 1
fi

if ! docker compose exec -T postgres pg_dump -U "$PGUSER_NAME" "$PGDATABASE_NAME" | gzip > "$DB_OUT"; then
  rm -f "$DB_OUT"
  echo "pg_dump failed (is the stack running?)" >&2
  exit 1
fi
gzip -t "$DB_OUT"
echo "wrote $DB_OUT ($(du -h "$DB_OUT" | cut -f1))"

if [ "$WITH_DATA" -eq 1 ]; then
  DATA_OUT="$OUTPUT_DIR/artex-data-$TS.tar.gz"
  # data/ contains files written by the container (root); unreadable ones make
  # tar exit 2. Fail loudly rather than ship a partial archive.
  if ! tar -czf "$DATA_OUT" data 2>"$OUTPUT_DIR/.tar.err"; then
    rm -f "$DATA_OUT"
    echo "data archive failed (run as root so container-written files are readable):" >&2
    head -5 "$OUTPUT_DIR/.tar.err" >&2
    rm -f "$OUTPUT_DIR/.tar.err"
    exit 1
  fi
  rm -f "$OUTPUT_DIR/.tar.err"
  echo "wrote $DATA_OUT ($(du -h "$DATA_OUT" | cut -f1))"
fi

if [ "$WITH_KEYS" -eq 1 ]; then
  KEYS_OUT="$OUTPUT_DIR/artex-keys-$TS.tar.gz"
  if [ ! -d keys ]; then
    echo "keys archive requested (--with-keys) but keys/ directory does not exist" >&2
    exit 1
  fi
  if ! tar -czf "$KEYS_OUT" keys 2>"$OUTPUT_DIR/.tar-keys.err"; then
    rm -f "$KEYS_OUT"
    echo "keys archive failed (check permissions on keys/):" >&2
    head -5 "$OUTPUT_DIR/.tar-keys.err" >&2
    rm -f "$OUTPUT_DIR/.tar-keys.err"
    exit 1
  fi
  rm -f "$OUTPUT_DIR/.tar-keys.err"
  echo "wrote $KEYS_OUT ($(du -h "$KEYS_OUT" | cut -f1))"
fi

prune() {
  ls -1t "$OUTPUT_DIR"/$1 2>/dev/null | tail -n +$((KEEP + 1)) | while IFS= read -r old; do
    echo "pruning $old"
    rm -f "$old"
  done
}
prune 'artex-db-*.sql.gz'
[ "$WITH_DATA" -eq 1 ] && prune 'artex-data-*.tar.gz'
[ "$WITH_KEYS" -eq 1 ] && prune 'artex-keys-*.tar.gz'
echo "backup complete ($KEEP newest kept)"
