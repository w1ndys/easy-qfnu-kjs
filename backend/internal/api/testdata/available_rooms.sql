-- Synthetic data for the local query API. Load in a transaction in a dedicated database.
-- Re-loading replaces only this fixture. An unrelated active snapshot causes a rollback.
DELETE FROM active_snapshot WHERE snapshot_id = '74980120-5200-4000-8000-000000000001';
DELETE FROM snapshots WHERE id = '74980120-5200-4000-8000-000000000001';
DELETE FROM sync_runs WHERE id = '74980120-5200-4000-8000-000000000001';

INSERT INTO sync_runs (id, trigger, state, phase, scope, term, finished_at)
VALUES ('74980120-5200-4000-8000-000000000001', 'query_fixture', 'succeeded', 'published', '{}', '2026-2027-1', now());

INSERT INTO snapshots (id, state, term, mode, first_monday, coverage_start, coverage_end, published_at, details_complete)
VALUES ('74980120-5200-4000-8000-000000000001', 'published', '2026-2027-1', 'fixture',
        '2026-12-07', '2026-12-07', '2026-12-13', now(), true);

INSERT INTO snapshot_rooms (snapshot_id, campus_id, building_id, upstream_id, campus_name, building_name, name)
SELECT a.id, r.*
FROM (VALUES ('74980120-5200-4000-8000-000000000001'::uuid)) AS a(id)
CROSS JOIN (VALUES
    ('A', 'B1', 'R1', '样本校区', '测试教学楼', '101'),
    ('A', 'B1', 'R2', '样本校区', '测试教学楼', '102'),
    ('A', 'B1', 'R3', '样本校区', '测试教学楼', '103'),
    ('A', 'B1', 'R4', '样本校区', '测试教学楼', '104'),
    ('A', 'B2', 'R1', '样本校区', '测试实验楼', '301'),
    ('B', 'B1', 'R1', '另一校区', '测试教学楼', '201')
) AS r(campus_id, building_id, upstream_id, campus_name, building_name, name);

INSERT INTO snapshot_blocks (snapshot_id, weekday, code, sections, start_time, end_time)
VALUES
    ('74980120-5200-4000-8000-000000000001', 1, '0102', ARRAY[1, 2], '08:00', '09:30'),
    ('74980120-5200-4000-8000-000000000001', 1, '0304', ARRAY[3, 4], '10:00', '11:30'),
    ('74980120-5200-4000-8000-000000000001', 2, '0102', ARRAY[1, 2], '08:00', '09:30'),
    ('74980120-5200-4000-8000-000000000001', 3, '0102', ARRAY[1, 2], '08:00', '09:30'),
    ('74980120-5200-4000-8000-000000000001', 3, '0304', ARRAY[3, 4], '10:00', '11:30'),
    ('74980120-5200-4000-8000-000000000001', 3, '0506', ARRAY[5, 6], '14:00', '15:30');

INSERT INTO matrix_jobs (snapshot_id, campus_id, building_id, week, context)
VALUES
    ('74980120-5200-4000-8000-000000000001', 'A', 'B1', 1, '{}'),
    ('74980120-5200-4000-8000-000000000001', 'A', 'B2', 1, '{}'),
    ('74980120-5200-4000-8000-000000000001', 'B', 'B1', 1, '{}');

INSERT INTO observations (snapshot_id, campus_id, building_id, room_id, matrix_id, date, weekday, block_code, raw, state, detail_state)
SELECT j.snapshot_id, j.campus_id, j.building_id, o.room_id, j.id, DATE '2026-12-07', 1,
       o.block_code, o.raw, o.state, o.detail_state
FROM (VALUES
    ('A', 'B1', 'R1', '0102', '', 'free', 'not_applicable'),
    ('A', 'B1', 'R2', '0102', '◆', 'teaching', 'unavailable'),
    ('A', 'B1', 'R3', '0102', '?', 'unknown', 'empty'),
    ('A', 'B1', 'R1', '0304', '◆', 'teaching', 'ready'),
    ('A', 'B2', 'R1', '0102', '', 'free', 'not_applicable'),
    ('A', 'B2', 'R1', '0304', '◆', 'teaching', 'empty'),
    ('B', 'B1', 'R1', '0102', '', 'free', 'not_applicable')
) AS o(campus_id, building_id, room_id, block_code, raw, state, detail_state)
JOIN matrix_jobs j ON j.snapshot_id = '74980120-5200-4000-8000-000000000001'
    AND j.campus_id = o.campus_id AND j.building_id = o.building_id AND j.week = 1;

INSERT INTO cell_details (observation_id, ordinal, fields)
SELECT o.id, d.ordinal, d.fields::jsonb
FROM observations o
JOIN (VALUES
    ('A', 'B1', 'R1', '0304', 0, '{"教室状态":"正常上课","教室":"测试教学楼101","时间":"合成时间A","节次":"0304","周次":"1-5,7-16","时间标志":"单双周","备注":"合成备注A","申请人":"合成申请人A","课程":"合成课程A","任课教师":"合成教师A"}'),
    ('A', 'B1', 'R1', '0304', 1, '{"教室状态":"正常上课","教室":"测试教学楼101","时间":"合成时间B","周次":"2-16","时间标志":"双周","备注":"合成备注B","申请人":"合成申请人B","课程":"合成课程B","任课教师":"合成教师B"}')
) AS d(campus_id, building_id, room_id, block_code, ordinal, fields)
ON o.snapshot_id = '74980120-5200-4000-8000-000000000001'
    AND o.campus_id = d.campus_id AND o.building_id = d.building_id
    AND o.room_id = d.room_id AND o.date = DATE '2026-12-07' AND o.block_code = d.block_code;

-- Wednesday range: 102 is occupied, 103 is missing, and 104 is unknown in
-- the middle block. Room 301 is occupied in the last block.
WITH cells AS (
    SELECT r.snapshot_id, r.campus_id, r.building_id, r.upstream_id, j.id, b.code,
           CASE WHEN (r.name = '102' AND b.code = '0304') OR (r.name = '301' AND b.code = '0506') THEN 'teaching'
                WHEN r.name = '104' AND b.code = '0304' THEN 'unknown'
                ELSE 'free' END AS state
    FROM snapshot_rooms r
    JOIN matrix_jobs j USING (snapshot_id, campus_id, building_id)
    JOIN snapshot_blocks b USING (snapshot_id)
    WHERE r.snapshot_id = '74980120-5200-4000-8000-000000000001' AND j.week = 1 AND b.weekday = 3
      AND (r.name <> '103' OR b.code <> '0304')
)
INSERT INTO observations (snapshot_id, campus_id, building_id, room_id, matrix_id, date, weekday, block_code, raw, state, detail_state)
SELECT snapshot_id, campus_id, building_id, upstream_id, id, DATE '2026-12-09', 3, code,
       CASE state WHEN 'teaching' THEN '◆' WHEN 'unknown' THEN '?' ELSE '' END,
       state, CASE WHEN state = 'free' THEN 'not_applicable' ELSE 'empty' END
FROM cells;

INSERT INTO active_snapshot (snapshot_id) VALUES ('74980120-5200-4000-8000-000000000001');
