#!/usr/bin/env bash
set -euo pipefail
umask 077

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root_dir=$(cd "$script_dir/../.." && pwd)
project=${KJS_LOAD_PROJECT:-kjs-load-drill}
port=${KJS_LOAD_PORT:-18091}
subnet=${KJS_LOAD_SUBNET:-172.31.249.0/24}
image_tag=${KJS_LOAD_IMAGE_TAG:-load-drill}
duration=${KJS_LOAD_DURATION_SECONDS:-300}
sync_cycles=${KJS_LOAD_SYNC_CYCLES:-2}
work_dir=${KJS_LOAD_WORK_DIR:-"$root_dir/.local/load-drill"}
result_dir="$work_dir/results"
backup_dir="$work_dir/backups"
env_file="$work_dir/load.env"
compose_file="$root_dir/deploy/compose.production.yaml"
overlay_file="$root_dir/deploy/compose.load.yaml"
base_url="http://127.0.0.1:$port"
cookie_jar="$work_dir/admin.cookies"
csrf=""
admin_hash='$2a$12$QRlIlV5yHGPWWUUmMOH7Fee7Y7r1Bq8J/BhfwkMKV/QboRnB5INDq'

export KJS_ENV_FILE="$env_file"

compose() {
    docker compose -p "$project" \
        -f "$compose_file" \
        -f "$overlay_file" \
        --env-file "$env_file" "$@"
}

psql_db() {
    compose exec -T db psql -v ON_ERROR_STOP=1 -U kjs -d kjs -At -F $'\t' -c "$1"
}

context_snapshot() {
    curl -fsS "$base_url/api/v1/context" | jq -r '.meta.snapshot_id'
}

set_fake() {
    compose exec -T fake-upstream python -c \
        "import urllib.request; print(urllib.request.urlopen('http://127.0.0.1:9000/__control?$1').read().decode())" \
        >/dev/null
}

wait_ready() {
    local attempt
    for attempt in $(seq 1 60); do
        if curl -fsS "$base_url/readyz" >/dev/null 2>&1; then
            return 0
        fi
        sleep 1
    done
    echo "backend readiness timed out" >&2
    return 1
}

wait_run_terminal() {
    local run_id=$1 attempts=${2:-120} state
    local attempt
    for attempt in $(seq 1 "$attempts"); do
        state=$(psql_db "SELECT state FROM sync_runs WHERE id='$run_id'")
        case "$state" in
            succeeded|partial|failed|cancelled|interrupted)
                echo "$state"
                return 0
                ;;
        esac
        sleep 0.5
    done
    echo "$state"
    return 0
}

admin_login() {
    local response
    rm -f "$cookie_jar"
    response=$(curl -fsS -c "$cookie_jar" \
        -H "Origin: $base_url" \
        -H "Content-Type: application/json" \
        --data '{"username":"admin","password":"load-drill-admin"}' \
        "$base_url/api/v1/admin/session")
    csrf=$(printf '%s' "$response" | jq -r '.data.csrf_token')
    test -n "$csrf"
}

admin_start() {
    curl -fsS -b "$cookie_jar" \
        -H "Origin: $base_url" \
        -H "X-CSRF-Token: $csrf" \
        -X POST \
        "$base_url/api/v1/admin/runs" |
        jq -r '.data.run_id'
}

admin_cancel() {
    local run_id=$1
    curl -fsS -b "$cookie_jar" \
        -H "Origin: $base_url" \
        -H "X-CSRF-Token: $csrf" \
        -X POST \
        "$base_url/api/v1/admin/runs/$run_id/cancel" \
        >/dev/null
}

write_environment() {
    mkdir -p "$work_dir"
    cat >"$env_file" <<EOF
COMPOSE_PROJECT_NAME=$project
IMAGE_TAG=$image_tag
BIND_ADDRESS=127.0.0.1
HTTP_PORT=$port
KJS_SUBNET=$subnet
POSTGRES_USER=kjs
POSTGRES_PASSWORD=load_drill_only_password
POSTGRES_DB=kjs
DATABASE_URL=postgres://kjs:load_drill_only_password@db:5432/kjs?sslmode=disable&application_name=kjs_load&pool_max_conns=10
ADMIN_USERNAME=admin
ADMIN_PASSWORD_HASH='$admin_hash'
SESSION_SECRET=load-drill-only-session-secret-0123456789abcdef
ADMIN_COOKIE_SECURE=false
UPSTREAM_URL=http://fake-upstream:9000
JW_USERNAME=load-drill
JW_PASSWORD=load-drill-only
OCR_BASE_URL=http://fake-upstream:9000
OCR_TIMEOUT=15s
UPSTREAM_INTERVAL=1ms
UPSTREAM_TIMEOUT=30s
SYNC_ENABLED=false
SYNC_CRON=0 3 * * *
SYNC_TIMEOUT=30m
SYNC_ALLOW_PARTIAL=false
SYNC_BUILDINGS=
SNAPSHOT_RETENTION=24h
ROOM_QUERY_RETENTION=2160h
PUBLIC_STALE_AFTER=168h
PUBLIC_RATE_LIMIT_PER_MINUTE=1800
PUBLIC_RATE_LIMIT_BURST=100
PUBLIC_TRUSTED_PROXIES=$subnet
EOF
    chmod 600 "$env_file"
}

capture_environment() {
    mkdir -p "$result_dir"
    {
        echo "date_utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
        echo "git_revision=$(git -C "$root_dir" rev-parse HEAD)"
        echo "host=$(uname -a)"
        echo "host_cpus=$(sysctl -n hw.ncpu 2>/dev/null || nproc 2>/dev/null || echo unknown)"
        echo "host_memory_bytes=$(sysctl -n hw.memsize 2>/dev/null || awk '/MemTotal/ {print $2 * 1024}' /proc/meminfo 2>/dev/null || echo unknown)"
        echo "go=$(go version)"
        echo "python=$(python3 --version)"
        echo "docker=$(docker version --format '{{.Server.Version}}')"
        echo "compose=$(docker compose version)"
        echo "disk:"
        df -h "$root_dir"
    } >"$result_dir/environment.txt"
    docker info --format \
        'server={{.ServerVersion}} os={{.OperatingSystem}} arch={{.Architecture}} cpus={{.NCPU}} memory={{.MemTotal}}' \
        >"$result_dir/docker-info.txt"
    docker image inspect \
        "easy-qfnu-kjs-backend:$image_tag" \
        "easy-qfnu-kjs-web:$image_tag" \
        >"$result_dir/images.json"
}

capture_database_metadata() {
    psql_db "SELECT version()" >"$result_dir/db-version.txt"
    psql_db "SELECT name, setting, COALESCE(unit, '') FROM pg_settings WHERE name IN ('max_connections','shared_buffers','work_mem','maintenance_work_mem','effective_cache_size','random_page_cost','max_parallel_workers_per_gather','max_wal_size','checkpoint_timeout','checkpoint_completion_target','autovacuum_vacuum_cost_delay','autovacuum_vacuum_cost_limit') ORDER BY name" \
        >"$result_dir/db-settings.tsv"
    psql_db "SELECT c.relname, pg_size_pretty(pg_relation_size(c.oid)), pg_size_pretty(pg_total_relation_size(c.oid)) FROM pg_class c WHERE c.relname IN ('observations','cell_details','snapshot_rooms','snapshot_blocks','matrix_jobs','sync_runs','sync_errors','room_query_events') ORDER BY c.relname" \
        >"$result_dir/table-sizes.tsv"
    psql_db "SELECT indexname, pg_size_pretty(pg_relation_size(indexname::regclass)) FROM pg_indexes WHERE tablename IN ('observations','snapshot_rooms','cell_details','room_query_events') ORDER BY tablename, indexname" \
        >"$result_dir/index-sizes.tsv"
    psql_db "SELECT xact_commit, xact_rollback, deadlocks, temp_files, temp_bytes, blks_read, blks_hit FROM pg_stat_database WHERE datname=current_database()" \
        >"$result_dir/db-stats-before.tsv"
    psql_db "SELECT row_to_json(c) FROM pg_stat_checkpointer c" \
        >"$result_dir/checkpointer-before.json"
    psql_db "SELECT relname, n_ins_since_vacuum, COALESCE(last_vacuum::text,''), COALESCE(last_autovacuum::text,''), COALESCE(last_analyze::text,''), COALESCE(last_autoanalyze::text,'') FROM pg_stat_user_tables WHERE relname='observations'" \
        >"$result_dir/autovacuum-before.tsv"
}

mutate_fixture() {
    compose exec -T db psql -v ON_ERROR_STOP=1 -U kjs -d kjs <<'SQL'
WITH active AS (SELECT snapshot_id FROM active_snapshot),
victims AS (
    SELECT o.id
    FROM observations o
    JOIN active a ON o.snapshot_id = a.snapshot_id
    ORDER BY o.id
    LIMIT 700
)
DELETE FROM observations
WHERE id IN (SELECT id FROM victims);

WITH active AS (SELECT snapshot_id FROM active_snapshot),
victims AS (
    SELECT o.id
    FROM observations o
    JOIN active a ON o.snapshot_id = a.snapshot_id
    WHERE o.state <> 'free'
      AND o.detail_state IN ('ready', 'empty')
    ORDER BY o.id
    LIMIT 20
)
UPDATE observations o
SET detail_state = 'unavailable'
FROM victims v
WHERE o.id = v.id;

DELETE FROM cell_details d
USING observations o
WHERE d.observation_id = o.id
  AND o.snapshot_id = (SELECT snapshot_id FROM active_snapshot)
  AND o.detail_state = 'unavailable';

UPDATE snapshots
SET details_complete = false
WHERE id = (SELECT snapshot_id FROM active_snapshot);
SQL
    psql_db "SELECT state, count(*) FROM observations WHERE snapshot_id=(SELECT snapshot_id FROM active_snapshot) GROUP BY state ORDER BY state" \
        >"$result_dir/observation-states.tsv"
    psql_db "SELECT detail_state, count(*) FROM observations WHERE snapshot_id=(SELECT snapshot_id FROM active_snapshot) GROUP BY detail_state ORDER BY detail_state" \
        >"$result_dir/detail-states.tsv"
    psql_db "SELECT count(*) FROM (SELECT observation_id FROM cell_details d JOIN observations o ON o.id=d.observation_id WHERE o.snapshot_id=(SELECT snapshot_id FROM active_snapshot) GROUP BY observation_id HAVING count(*) > 1) multi" \
        >"$result_dir/multi-detail-cells.txt"
}

capture_plans() {
    local sid=$1 date=$2 weekday campus coverage_start coverage_end
    weekday=$(python3 -c "from datetime import datetime; print(datetime.fromisoformat('$date').isoweekday())")
    campus=$(psql_db "SELECT campus_id FROM snapshot_rooms WHERE snapshot_id='$sid' ORDER BY building_id, upstream_id LIMIT 1")
    read -r coverage_start coverage_end <<<"$(psql_db "SELECT coverage_start, coverage_end FROM snapshots WHERE id='$sid'")"

    compose exec -T db psql -v ON_ERROR_STOP=1 -v sid="$sid" -v qdate="$date" -v weekday="$weekday" -v campus="$campus" \
        -U kjs -d kjs -At >"$result_dir/plan-available.json" <<'SQL'
EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)
SELECT r.upstream_id, r.name, r.building_name, r.campus_name, r.building_id
FROM (
    SELECT o.building_id, o.room_id
    FROM observations o
    WHERE o.snapshot_id = :'sid'::uuid
      AND o.date = :'qdate'::date
      AND o.weekday = :'weekday'::smallint
      AND o.block_code = ANY(ARRAY['0102','0304']::text[])
      AND o.campus_id = :'campus'
      AND o.state = 'free'
    GROUP BY o.building_id, o.room_id
    HAVING count(*) = 2
) available
JOIN snapshot_rooms r
  ON r.snapshot_id = :'sid'::uuid
 AND r.campus_id = :'campus'
 AND r.building_id = available.building_id
 AND r.upstream_id = available.room_id
ORDER BY available.building_id, available.room_id
LIMIT 20 OFFSET 0;
SQL

    compose exec -T db psql -v ON_ERROR_STOP=1 -v sid="$sid" -v qdate="$date" -v weekday="$weekday" -v campus="$campus" \
        -U kjs -d kjs -At >"$result_dir/plan-day.json" <<'SQL'
EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)
SELECT b.code, b.sections, b.start_time, b.end_time, COALESCE(o.state, 'missing')
FROM snapshot_blocks b
LEFT JOIN observations o
  ON o.snapshot_id = b.snapshot_id
 AND o.weekday = b.weekday
 AND o.campus_id = :'campus'
 AND o.building_id = 'B001'
 AND o.room_id = 'R100'
 AND o.date = :'qdate'::date
 AND o.block_code = b.code
WHERE b.snapshot_id = :'sid'::uuid
  AND b.weekday = :'weekday'::smallint
ORDER BY b.start_time, b.code;
SQL

    compose exec -T db psql -v ON_ERROR_STOP=1 -v sid="$sid" -v qdate="$date" -v weekday="$weekday" -v campus="$campus" \
        -U kjs -d kjs -At >"$result_dir/plan-details.json" <<'SQL'
EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)
SELECT o.state, o.detail_state,
       COALESCE((
           SELECT jsonb_agg(jsonb_build_object(
               'course', d.fields->>'课程',
               'raw_weeks', d.fields->>'周次',
               'time_flag', d.fields->>'时间标志'
           ) ORDER BY d.ordinal)
           FROM cell_details d
           WHERE d.observation_id = o.id
       ), '[]'::jsonb)
FROM observations o
WHERE o.snapshot_id = :'sid'::uuid
  AND o.campus_id = :'campus'
  AND o.building_id = 'B001'
  AND o.room_id = 'R100'
  AND o.date = :'qdate'::date
  AND o.weekday = :'weekday'::smallint
  AND o.block_code = '0102';
SQL

    compose exec -T db psql -v ON_ERROR_STOP=1 -v sid="$sid" -v qdate="$date" -v weekday="$weekday" -v campus="$campus" -v cstart="$coverage_start" -v cend="$coverage_end" \
        -U kjs -d kjs -At >"$result_dir/plan-screen-heatmap.json" <<'SQL'
EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)
WITH bounds AS (
    SELECT GREATEST(date_trunc('week', :'qdate'::date)::date, :'cstart'::date) AS first_day,
           LEAST(date_trunc('week', :'qdate'::date)::date + 6, :'cend'::date) AS last_day
),
days AS (
    SELECT generate_series(first_day, last_day, interval '1 day')::date AS date
    FROM bounds
),
scope AS (
    SELECT count(*) AS rooms FROM snapshot_rooms WHERE snapshot_id = :'sid'::uuid
),
observed AS (
    SELECT date, block_code,
           count(*) AS observed,
           count(*) FILTER (WHERE state = 'free') AS free,
           count(*) FILTER (WHERE state IN ('teaching','borrowed','locked','exam','fixed_change','temporary_change','cross_mode')) AS occupied,
           count(*) FILTER (WHERE state = 'compound') AS composite,
           count(*) FILTER (WHERE state = 'unknown') AS unknown
    FROM observations
    WHERE snapshot_id = :'sid'::uuid
      AND date BETWEEN (SELECT first_day FROM bounds) AND (SELECT last_day FROM bounds)
    GROUP BY date, block_code
)
SELECT d.date, b.weekday, b.code, b.sections, b.start_time, b.end_time,
       scope.rooms, COALESCE(o.free,0), COALESCE(o.occupied,0),
       COALESCE(o.composite,0), COALESCE(o.unknown,0),
       GREATEST(scope.rooms - COALESCE(o.observed,0), 0)
FROM days d
JOIN snapshot_blocks b
  ON b.snapshot_id = :'sid'::uuid
 AND b.weekday = EXTRACT(ISODOW FROM d.date)::smallint
CROSS JOIN scope
LEFT JOIN observed o ON o.date = d.date AND o.block_code = b.code
ORDER BY d.date, b.start_time, b.code;
SQL
}

summarize_activity() {
    python3 - "$result_dir/activity.tsv" >"$result_dir/activity-summary.json" <<'PY'
import json
import sys

rows = []
with open(sys.argv[1], encoding="utf-8") as handle:
    for line in handle:
        fields = line.strip().split("\t")
        if len(fields) == 8:
            rows.append([int(float(value)) for value in fields])

if rows:
    summary = {
        "samples": len(rows),
        "backend_connections_avg": round(sum(row[1] for row in rows) / len(rows), 2),
        "backend_connections_max": max(row[1] for row in rows),
        "backend_active_max": max(row[2] for row in rows),
        "lock_wait_samples": sum(1 for row in rows if row[3] > 0),
        "lock_wait_max_queries": max(row[3] for row in rows),
        "not_granted_locks_max": max(row[4] for row in rows),
        "io_wait_samples": sum(1 for row in rows if row[5] > 0),
        "autovacuum_active_samples": sum(1 for row in rows if row[6] > 0),
        "cleanup_active_samples": sum(1 for row in rows if row[7] > 0),
    }
else:
    summary = {"samples": 0}
print(json.dumps(summary, ensure_ascii=False, indent=2))
PY
}

backup_while_syncing() {
    local running_state backup_state
    local attempt
    for attempt in $(seq 1 240); do
        running_state=$(psql_db "SELECT state || ':' || phase FROM sync_runs ORDER BY started_at DESC LIMIT 1")
        if [[ "$running_state" == running:* ]]; then
            break
        fi
        sleep 0.5
    done
    if [[ "$running_state" != running:* ]]; then
        echo "writer sync was not observed running before backup" >&2
        return 1
    fi
    KJS_BACKUP_DIR="$backup_dir" "$root_dir/deploy/backup/backup.sh" \
        >"$result_dir/backup.log" 2>&1
    backup_state=$(psql_db "SELECT state || ':' || phase FROM sync_runs ORDER BY started_at DESC LIMIT 1")
    {
        echo "sync_before=$running_state"
        echo "sync_after=$backup_state"
    } >"$result_dir/backup-concurrency.txt"
    KJS_BACKUP_DIR="$backup_dir" "$root_dir/deploy/backup/check-freshness.sh" \
        >"$result_dir/backup-freshness.log" 2>&1
}

run_performance_phase() {
    local load_pid sampler_pid writer_pid load_rc writer_rc
    local date sid initial_sid
    date=$(TZ=Asia/Shanghai date +%F)
    initial_sid=$(context_snapshot)
    mkdir -p "$result_dir" "$backup_dir"
    rm -f "$backup_dir"/kjs-* "$backup_dir"/latest-success

    python3 "$script_dir/load.py" \
        --base-url "$base_url" \
        --duration "$duration" \
        --rps 20 \
        --users 100 \
        --require-switch \
        --output "$result_dir/perf.json" \
        >"$result_dir/load.log" 2>&1 &
    load_pid=$!
    sleep 3

    (
        while kill -0 "$load_pid" 2>/dev/null; do
            compose exec -T -e PGAPPNAME=kjs_load_sampler db \
                psql -U kjs -d kjs -At -F $'\t' -c "
                    SELECT extract(epoch from clock_timestamp())::bigint,
                           count(*) FILTER (WHERE application_name='kjs_load'),
                           count(*) FILTER (WHERE application_name='kjs_load' AND state='active'),
                           count(*) FILTER (WHERE wait_event_type='Lock'),
                           (SELECT count(*) FROM pg_locks WHERE NOT granted),
                           count(*) FILTER (WHERE application_name='kjs_load' AND wait_event_type='IO'),
                           count(*) FILTER (WHERE backend_type='autovacuum worker' AND state='active'),
                           count(*) FILTER (WHERE application_name='kjs_load' AND state='active' AND ltrim(query) ILIKE 'WITH victims%')
                    FROM pg_stat_activity
                    WHERE datname=current_database()" \
                2>/dev/null || true
            sleep 1
        done
    ) >"$result_dir/activity.tsv" &
    sampler_pid=$!

    (
        set -e
        for cycle in $(seq 1 "$sync_cycles"); do
            echo "writer cycle $cycle"
            compose exec -T backend /app/kjs sync once
        done
    ) >"$result_dir/writer.log" 2>&1 &
    writer_pid=$!

    backup_while_syncing

    set +e
    wait "$load_pid"
    load_rc=$?
    wait "$writer_pid"
    writer_rc=$?
    set -e
    wait "$sampler_pid" 2>/dev/null || true

    sid=$(context_snapshot)
    psql_db "SELECT id, state, COALESCE(replaced_at::text,''), COALESCE(published_at::text,'') FROM snapshots ORDER BY created_at, id" \
        >"$result_dir/snapshots-after-perf.tsv"
    psql_db "SELECT id, trigger, state, phase, matrices_done, matrices_total, details_done, details_failed, error_code FROM sync_runs ORDER BY started_at" \
        >"$result_dir/runs-after-perf.tsv"
    psql_db "SELECT xact_commit, xact_rollback, deadlocks, temp_files, temp_bytes, blks_read, blks_hit FROM pg_stat_database WHERE datname=current_database()" \
        >"$result_dir/db-stats-after.tsv"
    psql_db "SELECT row_to_json(c) FROM pg_stat_checkpointer c" \
        >"$result_dir/checkpointer-after.json"
    psql_db "SELECT relname, n_ins_since_vacuum, COALESCE(last_vacuum::text,''), COALESCE(last_autovacuum::text,''), COALESCE(last_analyze::text,''), COALESCE(last_autoanalyze::text,'') FROM pg_stat_user_tables WHERE relname='observations'" \
        >"$result_dir/autovacuum-after.tsv"
    summarize_activity
    capture_plans "$sid" "$date"

    if [[ "$writer_rc" -ne 0 ]]; then
        echo "writer cycle failed; see $result_dir/writer.log" >&2
        return 1
    fi
    if (( sync_cycles >= 2 )); then
        if [[ "$(psql_db "SELECT count(*) FROM snapshots WHERE id='$initial_sid'")" != "1" ]]; then
            echo "performance phase unexpectedly removed a superseded snapshot" >&2
            return 1
        fi
        if [[ "$(jq '.by_snapshot | length' "$result_dir/perf.json")" -lt 3 ]]; then
            echo "performance phase did not observe both snapshot switches" >&2
            return 1
        fi
    fi
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$initial_sid" >/dev/null
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$sid" >/dev/null
    if [[ "$load_rc" -ne 0 ]]; then
        echo "load target failed; inspect $result_dir/perf.json" >&2
        return 1
    fi
}

run_cleanup_phase() {
    local previous_active old_ids changed_sync
    local load_pid probe_rc
    local old_count
    old_count=$(psql_db "SELECT count(*) FROM snapshots WHERE state='superseded' AND replaced_at < now()-interval '2 seconds'")
    if [[ "$old_count" == "0" ]]; then
        compose exec -T backend /app/kjs sync once >"$result_dir/cleanup-warmup.log" 2>&1
        sleep 3
    fi
    previous_active=$(context_snapshot)
    old_ids=$(psql_db "SELECT id FROM snapshots WHERE state='superseded' AND replaced_at < now()-interval '2 seconds' ORDER BY created_at" | paste -sd, -)

    python3 "$script_dir/load.py" \
        --base-url "$base_url" \
        --duration 90 \
        --rps 2 \
        --users 10 \
        --require-switch \
        --output "$result_dir/cleanup-probe.json" \
        >"$result_dir/cleanup-probe.log" 2>&1 &
    load_pid=$!
    sleep 2
    compose exec -T -e SNAPSHOT_RETENTION=5s backend /app/kjs sync once \
        >"$result_dir/cleanup-sync.log" 2>&1
    changed_sync=$(context_snapshot)
    set +e
    wait "$load_pid"
    probe_rc=$?
    set -e

    {
        echo "previous_active=$previous_active"
        echo "new_active=$changed_sync"
        echo "expired_before_cleanup=$old_ids"
        echo "probe_exit_code=$probe_rc"
        echo "old_snapshot_status=$(curl -sS -o /dev/null -w '%{http_code}' "$base_url/api/v1/catalog?snapshot_id=$previous_active")"
        echo "new_snapshot_status=$(curl -sS -o /dev/null -w '%{http_code}' "$base_url/api/v1/catalog?snapshot_id=$changed_sync")"
        echo "remaining_expired=$(psql_db "SELECT count(*) FROM snapshots WHERE id IN (SELECT unnest(string_to_array('$old_ids', ',')::uuid[]))")"
    } >"$result_dir/fault-cleanup.txt"
    if [[ "$changed_sync" == "$previous_active" ]]; then
        echo "cleanup sync did not publish a new snapshot" >&2
        return 1
    fi
    if [[ "$probe_rc" -ne 0 ]]; then
        echo "cleanup concurrency probe missed its latency or error target" >&2
        return 1
    fi
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$previous_active" >/dev/null
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$changed_sync" >/dev/null
    if [[ -n "$old_ids" && "$(psql_db "SELECT count(*) FROM snapshots WHERE id IN (SELECT unnest(string_to_array('$old_ids', ',')::uuid[]))")" != "0" ]]; then
        echo "retention cleanup did not remove expired snapshots" >&2
        return 1
    fi
}

run_sync_expect_failure() {
    local label=$1 building=$2 expected_code=$3 before
    before=$(context_snapshot)
    set +e
    compose exec -T -e "SYNC_BUILDINGS=$building" backend /app/kjs sync once \
        >"$result_dir/fault-$label.log" 2>&1
    local return_code=$?
    set -e
    if [[ "$return_code" -eq 0 ]]; then
        echo "$label: sync unexpectedly succeeded" >&2
        return 1
    fi
    local state code
    state=$(psql_db "SELECT state FROM sync_runs ORDER BY started_at DESC LIMIT 1")
    code=$(psql_db "SELECT COALESCE(error_code,'') FROM sync_runs ORDER BY started_at DESC LIMIT 1")
    {
        echo "return_code=$return_code"
        echo "state=$state"
        echo "error_code=$code"
        echo "active_before=$before"
        echo "active_after=$(context_snapshot)"
    } >"$result_dir/fault-$label.txt"
    if [[ "$state" != failed || "$code" != *"$expected_code"* ]]; then
        echo "$label: expected failed containing $expected_code, got $state/$code" >&2
        return 1
    fi
    if [[ "$(context_snapshot)" != "$before" ]]; then
        echo "$label: failed run changed the active snapshot" >&2
        return 1
    fi
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$before" >/dev/null
}

run_fault_phase() {
    local sid before new_sid run_id state collector_name job
    run_cleanup_phase
    sid=$(context_snapshot)
    admin_login

    set_fake "matrix_delay_ms=200"
    run_id=$(admin_start)
    sleep 1
    if [[ "$(psql_db "SELECT state FROM sync_runs WHERE id='$run_id'")" != running ]]; then
        echo "slow upstream run was not running" >&2
        return 1
    fi
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$sid" >/dev/null
    admin_cancel "$run_id"
    state=$(wait_run_terminal "$run_id")
    echo "cancelled=$state" >"$result_dir/fault-slow-cancel.txt"
    if [[ "$state" != cancelled || "$(context_snapshot)" != "$sid" ]]; then
        echo "slow upstream cancellation failed" >&2
        return 1
    fi
    sleep 1
    set_fake "matrix_delay_ms=0"

    set_fake "matrix_delay_ms=200"
    collector_name="${project}-collector"
    docker rm -f "$collector_name" >/dev/null 2>&1 || true
    compose run --rm --name "$collector_name" --no-deps -T \
        -e SYNC_BUILDINGS=B001 backend sync once \
        >"$result_dir/fault-kill-collector.log" 2>&1 &
    job=$!
    local collector_running=0
    for attempt in $(seq 1 80); do
        if [[ "$(psql_db "SELECT state FROM sync_runs ORDER BY started_at DESC LIMIT 1")" == running ]]; then
            collector_running=1
            break
        fi
        if ! kill -0 "$job" 2>/dev/null; then
            break
        fi
        sleep 0.25
    done
    if [[ "$collector_running" -ne 1 ]]; then
        echo "collector did not enter running state before kill" >&2
        return 1
    fi
    docker kill "$collector_name" >/dev/null
    set +e
    wait "$job"
    set -e
    before=$(context_snapshot)
    compose restart backend >/dev/null
    wait_ready
    run_id=$(psql_db "SELECT id FROM sync_runs ORDER BY started_at DESC LIMIT 1")
    state=$(psql_db "SELECT state FROM sync_runs WHERE id='$run_id'")
    {
        echo "state_after_reconcile=$state"
        echo "active_snapshot=$before"
    } >"$result_dir/fault-kill-collector.txt"
    if [[ "$state" != interrupted || "$(context_snapshot)" != "$sid" ]]; then
        echo "killed collector was not reconciled to interrupted" >&2
        return 1
    fi
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$sid" >/dev/null
    set_fake "matrix_delay_ms=0"

    set_fake "bad_matrix=1"
    run_sync_expect_failure bad-matrix B001 invalid_structure
    set_fake "bad_matrix=0"

    set_fake "session_expired=1"
    run_sync_expect_failure session-expired B001 session_expired
    set_fake "session_expired=0"

    set_fake "details_fail=1"
    run_sync_expect_failure details-no-partial B001 candidate_incomplete
    set_fake "details_fail=0"

    before=$(context_snapshot)
    set_fake "details_fail=1"
    set +e
    compose exec -T -e SYNC_BUILDINGS=B001 -e SYNC_ALLOW_PARTIAL=true \
        backend /app/kjs sync once >"$result_dir/fault-details-partial.log" 2>&1
    local partial_rc=$?
    set -e
    new_sid=$(context_snapshot)
    state=$(psql_db "SELECT state FROM sync_runs ORDER BY started_at DESC LIMIT 1")
    {
        echo "return_code=$partial_rc"
        echo "state=$state"
        echo "active_before=$before"
        echo "active_after=$new_sid"
        echo "details_complete=$(curl -fsS "$base_url/api/v1/context" | jq -r '.data.details_complete')"
        echo "old_snapshot_status=$(curl -sS -o /dev/null -w '%{http_code}' "$base_url/api/v1/catalog?snapshot_id=$before")"
    } >"$result_dir/fault-details-partial.txt"
    if [[ "$partial_rc" -ne 0 || "$state" != partial || "$new_sid" == "$before" ]]; then
        echo "explicit partial publication failed" >&2
        return 1
    fi
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$new_sid" >/dev/null
    set_fake "details_fail=0"

    sid=$(context_snapshot)
    set_fake "matrix_delay_ms=200"
    run_id=$(admin_start)
    sleep 1
    compose stop db >/dev/null
    local ready_code context_code
    ready_code=$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$base_url/readyz" || true)
    context_code=$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$base_url/api/v1/context" || true)
    sleep 1
    compose start db >/dev/null
    compose up -d --wait db >/dev/null
    wait_ready
    state=$(wait_run_terminal "$run_id" 20)
    if [[ "$state" == running ]]; then
        compose restart backend >/dev/null
        wait_ready
        state=$(psql_db "SELECT state FROM sync_runs WHERE id='$run_id'")
    fi
    {
        echo "readyz_during_db_stop=$ready_code"
        echo "context_during_db_stop=$context_code"
        echo "run_state_after_reconnect=$state"
        echo "active_before=$sid"
        echo "active_after=$(context_snapshot)"
    } >"$result_dir/fault-db-disconnect.txt"
    case "$state" in
        failed|interrupted|cancelled) ;;
        *)
            echo "database disconnect did not terminate the sync run: $state" >&2
            return 1
            ;;
    esac
    if [[ "$(context_snapshot)" != "$sid" ]]; then
        echo "database disconnect changed the active snapshot" >&2
        return 1
    fi
    curl -fsS "$base_url/api/v1/catalog?snapshot_id=$sid" >/dev/null
    set_fake "matrix_delay_ms=0"
}

cleanup() {
    if [[ "${KJS_LOAD_KEEP:-0}" != "1" ]]; then
        compose down -v --remove-orphans >/dev/null 2>&1 || true
    fi
}

main() {
    mkdir -p "$work_dir"
    if [[ "${KJS_LOAD_REUSE:-0}" == "1" ]]; then
        mkdir -p "$result_dir" "$backup_dir"
        trap cleanup EXIT
        wait_ready
    else
        rm -rf "$result_dir" "$backup_dir"
        mkdir -p "$result_dir" "$backup_dir"
        write_environment
        if [[ "${KJS_LOAD_SKIP_BUILD:-0}" != "1" ]]; then
            (cd "$root_dir" && IMAGE_TAG="$image_tag" task images)
        fi
        compose down -v --remove-orphans >/dev/null 2>&1 || true
        trap cleanup EXIT
        compose up -d --wait
        wait_ready

        capture_environment
        compose exec -T backend /app/kjs sync once >"$result_dir/initial-sync.log" 2>&1
        if [[ "$(psql_db "SELECT state FROM sync_runs ORDER BY started_at DESC LIMIT 1")" != succeeded ]]; then
            echo "initial load fixture sync did not publish" >&2
            return 1
        fi
        mutate_fixture
        capture_database_metadata
    fi
    if [[ "${KJS_LOAD_SKIP_PERF:-0}" != "1" ]]; then
        run_performance_phase
    fi
    if [[ "${KJS_LOAD_SKIP_FAULTS:-0}" == "1" ]]; then
        return 0
    fi
    run_fault_phase
    psql_db "SELECT id, trigger, state, phase, matrices_done, matrices_total, details_done, details_failed, COALESCE(error_code,'') FROM sync_runs ORDER BY started_at" \
        >"$result_dir/runs-final.tsv"
    psql_db "SELECT id, state FROM snapshots ORDER BY created_at, id" \
        >"$result_dir/snapshots-final.tsv"
    compose exec -T fake-upstream python -c \
        "import urllib.request; print(urllib.request.urlopen('http://127.0.0.1:9000/__stats').read().decode())" \
        >"$result_dir/upstream-stats.json"
}

main "$@"
