#!/usr/bin/env bash
set -euo pipefail
umask 077

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root_dir=$(cd "$script_dir/../.." && pwd)
compose_file=${KJS_COMPOSE_FILE:-"$root_dir/deploy/compose.production.yaml"}
env_file=${KJS_ENV_FILE:-"$root_dir/deploy/.env.production"}

backup_file=""
project=""
database=""
confirmation=""

usage() {
    cat >&2 <<'EOF'
usage: restore.sh --backup FILE --project PROJECT --database DB --confirm PROJECT:DB

The target database must already exist. Restore runs in a single transaction.
Restoring the production project name additionally requires
KJS_RESTORE_ALLOW_PRODUCTION=YES.
EOF
    exit 2
}

while (($#)); do
    case "$1" in
        --backup) backup_file=${2:-}; shift 2 ;;
        --project) project=${2:-}; shift 2 ;;
        --database) database=${2:-}; shift 2 ;;
        --confirm) confirmation=${2:-}; shift 2 ;;
        *) usage ;;
    esac
done

if [[ -z "$backup_file" || -z "$project" || -z "$database" || -z "$confirmation" ]]; then
    usage
fi
if [[ ! "$project" =~ ^[a-z0-9][a-z0-9_-]*$ ]]; then
    echo "restore refused: invalid target project" >&2
    exit 2
fi
if [[ ! "$database" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]]; then
    echo "restore refused: invalid target database name" >&2
    exit 2
fi
if [[ "$confirmation" != "$project:$database" ]]; then
    echo "restore refused: confirmation does not match target" >&2
    exit 2
fi
if [[ "$project" == "easy-qfnu-kjs" && "${KJS_RESTORE_ALLOW_PRODUCTION:-}" != "YES" ]]; then
    echo "restore refused: explicit production override required" >&2
    exit 2
fi
if [[ ! -f "$compose_file" || ! -f "$env_file" ]]; then
    echo "restore refused: compose or environment file missing" >&2
    exit 2
fi
if [[ ! -f "$backup_file" || ! -f "$backup_file.sha256" || ! -f "$backup_file.ok" ]]; then
    echo "restore refused: backup files are incomplete" >&2
    exit 1
fi

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    else
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

expected=$(awk '{print $1}' "$backup_file.sha256")
marker_sha=$(sed -n 's/^sha256=//p' "$backup_file.ok")
actual=$(sha256_file "$backup_file")
if [[ -z "$expected" || "$expected" != "$marker_sha" || "$expected" != "$actual" ]]; then
    echo "restore refused: backup checksum mismatch" >&2
    exit 1
fi

compose=(docker compose -p "$project" -f "$compose_file" --env-file "$env_file")
if ! "${compose[@]}" exec -T db sh -c \
    'pg_restore --clean --if-exists --no-owner --no-privileges --single-transaction -U "$POSTGRES_USER" -d "$1"' \
    -- "$database" <"$backup_file"; then
    echo "restore failed: pg_restore rejected the target or archive" >&2
    exit 1
fi

echo "restore complete target=$project:$database checksum=$actual"
