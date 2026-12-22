#!/usr/bin/env bash
set -euo pipefail

backup_dir=${KJS_BACKUP_DIR:-/var/backups/easy-qfnu-kjs}
max_age_hours=${KJS_BACKUP_MAX_AGE_HOURS:-26}

if [[ ! "$max_age_hours" =~ ^[1-9][0-9]*$ ]]; then
    echo "backup check failed: max age hours must be a positive integer" >&2
    exit 2
fi

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    else
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

file_mtime() {
    if stat -f %m "$1" >/dev/null 2>&1; then
        stat -f %m "$1"
    else
        stat -c %Y "$1"
    fi
}

latest_file="$backup_dir/latest-success"
if [[ ! -f "$latest_file" ]]; then
    echo "backup check failed: no successful backup marker" >&2
    exit 1
fi
latest=$(cat "$latest_file")
case "$latest" in
    kjs-*.dump) ;;
    *)
        echo "backup check failed: invalid latest-success pointer" >&2
        exit 1
        ;;
esac
if [[ "$latest" == */* ]]; then
    echo "backup check failed: invalid latest-success pointer" >&2
    exit 1
fi

dump="$backup_dir/$latest"
sha_file="$dump.sha256"
marker="$dump.ok"
if [[ ! -f "$dump" || ! -f "$sha_file" || ! -f "$marker" ]]; then
    echo "backup check failed: latest backup files are incomplete" >&2
    exit 1
fi

expected=$(awk '{print $1}' "$sha_file")
marker_sha=$(sed -n 's/^sha256=//p' "$marker")
actual=$(sha256_file "$dump")
if [[ -z "$expected" || "$expected" != "$marker_sha" || "$expected" != "$actual" ]]; then
    echo "backup check failed: checksum mismatch" >&2
    exit 1
fi

now=$(date -u +%s)
mtime=$(file_mtime "$dump")
age_seconds=$((now - mtime))
if (( age_seconds > max_age_hours * 3600 )); then
    echo "backup check failed: stale backup age_seconds=$age_seconds max_age_hours=$max_age_hours" >&2
    exit 1
fi

echo "backup fresh file=$latest age_seconds=$age_seconds sha256=$actual"
