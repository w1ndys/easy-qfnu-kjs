-- Synthetic published snapshot for the screen summary contract.
DELETE FROM active_snapshot WHERE snapshot_id = '74980120-5200-4000-8000-000000000007';
DELETE FROM snapshots WHERE id = '74980120-5200-4000-8000-000000000007';
DELETE FROM sync_runs WHERE id IN (
    '74980120-5200-4000-8000-000000000007',
    '74980120-5200-4000-8000-000000000008'
);

INSERT INTO sync_runs (id, trigger, state, phase, scope, term, started_at, finished_at, updated_at, error_code)
VALUES ('74980120-5200-4000-8000-000000000007', 'screen_fixture', 'partial', 'published',
        '{"buildings":["历史楼栋"],"allow_partial":true}', '2026-2027-1',
        '2026-12-07T03:50:00Z', '2026-12-07T04:00:00Z', '2026-12-07T04:00:00Z', 'upstream:private-old-run');

INSERT INTO sync_runs (id, trigger, state, phase, scope, term, started_at, updated_at,
                       matrices_total, matrices_done, details_total, details_done, details_failed, error_code)
VALUES ('74980120-5200-4000-8000-000000000008', 'cron', 'running', 'details',
        '{"buildings":["另一栋楼"],"allow_partial":false}', '2026-2027-2',
        '2026-12-07T05:00:00Z', '2026-12-07T05:05:00Z', 8, 8, 100, 42, 3, 'upstream:private-detail');

INSERT INTO snapshots (id, state, term, mode, first_monday, coverage_start, coverage_end,
                      published_at, details_complete)
VALUES ('74980120-5200-4000-8000-000000000007', 'published', '2026-2027-1', 'fixture',
        '2026-12-07', '2026-12-07', '2026-12-10', '2026-12-07T04:00:00Z', false);

INSERT INTO snapshot_rooms (snapshot_id, campus_id, building_id, upstream_id,
                            campus_name, building_name, name)
VALUES
    ('74980120-5200-4000-8000-000000000007', 'A', 'B1', 'R1', '样本校区', '测试教学楼', '101'),
    ('74980120-5200-4000-8000-000000000007', 'A', 'B1', 'R2', '样本校区', '测试教学楼', '102'),
    ('74980120-5200-4000-8000-000000000007', 'A', 'B1', 'R3', '样本校区', '测试教学楼', '103'),
    ('74980120-5200-4000-8000-000000000007', 'A', 'B1', 'R4', '样本校区', '测试教学楼', '104'),
    ('74980120-5200-4000-8000-000000000007', 'A', 'B1', 'R5', '样本校区', '测试教学楼', '105'),
    ('74980120-5200-4000-8000-000000000007', 'A', 'B2', 'R1', '样本校区', '测试实验楼', '301'),
    ('74980120-5200-4000-8000-000000000007', 'B', 'B1', 'R1', '另一校区', '测试教学楼', '201'),
    ('74980120-5200-4000-8000-000000000007', 'B', 'B1', 'R2', '另一校区', '测试教学楼', '202');

INSERT INTO snapshot_blocks (snapshot_id, weekday, code, sections, start_time, end_time)
VALUES
    ('74980120-5200-4000-8000-000000000007', 1, '0102', ARRAY[1, 2], '08:00', '09:30'),
    ('74980120-5200-4000-8000-000000000007', 1, '0304', ARRAY[3, 4], '10:00', '11:30'),
    ('74980120-5200-4000-8000-000000000007', 2, '0102', ARRAY[1, 2], '08:00', '09:30');

INSERT INTO matrix_jobs (snapshot_id, campus_id, building_id, week, context)
VALUES
    ('74980120-5200-4000-8000-000000000007', 'A', 'B1', 1, '{}'),
    ('74980120-5200-4000-8000-000000000007', 'A', 'B2', 1, '{}'),
    ('74980120-5200-4000-8000-000000000007', 'B', 'B1', 1, '{}');

INSERT INTO observations (snapshot_id, campus_id, building_id, room_id, matrix_id,
                          date, weekday, block_code, raw, state, detail_state)
SELECT j.snapshot_id, j.campus_id, j.building_id, o.room_id, j.id,
       DATE '2026-12-07', 1, '0102', o.raw, o.state, o.detail_state
FROM (VALUES
    ('A', 'B1', 'R1', '', 'free', 'not_applicable'),
    ('A', 'B1', 'R2', '◆', 'teaching', 'unavailable'),
    ('A', 'B1', 'R3', '◆Ｊ', 'compound', 'empty'),
    ('A', 'B1', 'R4', '?', 'unknown', 'empty'),
    ('A', 'B2', 'R1', 'Ｊ', 'borrowed', 'empty'),
    ('B', 'B1', 'R1', '', 'free', 'not_applicable')
) AS o(campus_id, building_id, room_id, raw, state, detail_state)
JOIN matrix_jobs j ON j.snapshot_id = '74980120-5200-4000-8000-000000000007'
    AND j.campus_id = o.campus_id AND j.building_id = o.building_id AND j.week = 1;

INSERT INTO observations (snapshot_id, campus_id, building_id, room_id, matrix_id,
                          date, weekday, block_code, raw, state, detail_state)
SELECT j.snapshot_id, j.campus_id, j.building_id, o.room_id, j.id,
       DATE '2026-12-08', 2, '0102', o.raw, o.state, o.detail_state
FROM (VALUES
    ('A', 'B1', 'R1', '', 'free', 'not_applicable'),
    ('A', 'B1', 'R2', '◆', 'teaching', 'empty'),
    ('A', 'B1', 'R3', '◆Ｊ', 'compound', 'empty'),
    ('B', 'B1', 'R1', '?', 'unknown', 'empty')
) AS o(campus_id, building_id, room_id, raw, state, detail_state)
JOIN matrix_jobs j ON j.snapshot_id = '74980120-5200-4000-8000-000000000007'
    AND j.campus_id = o.campus_id AND j.building_id = o.building_id AND j.week = 1;

INSERT INTO active_snapshot (snapshot_id)
VALUES ('74980120-5200-4000-8000-000000000007');
