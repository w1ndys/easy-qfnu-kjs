#!/usr/bin/env bash
set -euo pipefail
umask 077

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root_dir=$(cd "$script_dir/../.." && pwd)
compose_file=${KJS_COMPOSE_FILE:-"$root_dir/deploy/compose.production.yaml"}
env_file=${KJS_ENV_FILE:-"$root_dir/deploy/.env.production"}
backup_dir=${KJS_BACKUP_DIR:-/var/backups/easy-qfnu-kjs}
retention_days=${KJS_BACKUP_RETENTION_DAYS:-7}

if [[ ! "$retention_days" =~ ^[1-9][0-9]*$ ]]; then
    echo "backup failed: retention days must be a positive integer" >&2
    exit 2
fi
if [[ ! -f "$compose_file" || ! -f "$env_file" ]]; then
    echo "backup failed: compose or environment file missing" >&2
    exit 2
fi

mkdir -p "$backup_dir"
chmod 700 "$backup_dir"

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    else
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

timestamp=$(date -u +%Y%m%dT%H%M%SZ)
filename="kjs-${timestamp}.dump"
final_file="$backup_dir/$filename"
latest_file="$backup_dir/latest-success"
if [[ -e "$final_file" ]]; then
    echo "backup failed: destination already exists" >&2
    exit 2
fi

temp_dump="$backup_dir/.${filename}.tmp.$$"
temp_sha="$backup_dir/.${filename}.sha.tmp.$$"
temp_marker="$backup_dir/.${filename}.ok.tmp.$$"
temp_latest="$backup_dir/.latest.tmp.$$"
committed=0
cleanup() {
    rm -f "$temp_dump" "$temp_sha" "$temp_marker" "$temp_latest"
    if [[ "$committed" != 1 ]]; then
        rm -f "$final_file" "$final_file.sha256" "$final_file.ok"
    fi
}
trap cleanup EXIT

compose=(docker compose -f "$compose_file" --env-file "$env_file")
if ! "${compose[@]}" exec -T db sh -c \
    'pg_dump -Fc --no-owner --no-privileges -U "$POSTGRES_USER" -d "$POSTGRES_DB"' \
    >"$temp_dump"; then
    echo "backup failed: pg_dump returned an error" >&2
    exit 1
fi
if [[ ! -s "$temp_dump" ]]; then
    echo "backup failed: pg_dump produced an empty archive" >&2
    exit 1
fi

checksum=$(sha256_file "$temp_dump")
created_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)

mv "$temp_dump" "$final_file"
printf '%s  %s\n' "$checksum" "$filename" >"$temp_sha"
mv "$temp_sha" "$final_file.sha256"
printf 'created_at=%s\nsha256=%s\n' "$created_at" "$checksum" >"$temp_marker"
mv "$temp_marker" "$final_file.ok"
printf '%s\n' "$filename" >"$temp_latest"
mv "$temp_latest" "$latest_file"
committed=1

# Retention only runs after the new archive and latest-success pointer are committed.
current=$(cat "$latest_file")
find "$backup_dir" -maxdepth 1 -type f -name 'kjs-*.dump.ok' \
    -mmin +"$((retention_days * 1440))" -print |
while IFS= read -r marker; do
    dump=${marker%.ok}
    if [[ "$(basename "$dump")" == "$current" ]]; then
        continue
    fi
    rm -f "$marker" "$dump.sha256" "$dump"
done

echo "backup=$filename sha256=$checksum created_at=$created_at"
