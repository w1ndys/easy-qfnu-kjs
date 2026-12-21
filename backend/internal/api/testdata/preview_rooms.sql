-- Rolling preview data. Load with psql --single-transaction and ON_ERROR_STOP=1.
-- Shares the fixed test fixture's ID so either fixture can replace the other.
DELETE FROM active_snapshot WHERE snapshot_id = '74980120-5200-4000-8000-000000000001';
DELETE FROM snapshots WHERE id = '74980120-5200-4000-8000-000000000001';
DELETE FROM sync_runs WHERE id = '74980120-5200-4000-8000-000000000001';
DELETE FROM sync_runs WHERE id IN ('74980120-5200-4000-8000-000000000002', '74980120-5200-4000-8000-000000000003');
DELETE FROM room_query_events WHERE snapshot_id = '74980120-5200-4000-8000-000000000001';

INSERT INTO sync_runs (id, trigger, state, phase, scope, term, finished_at)
VALUES ('74980120-5200-4000-8000-000000000001', 'query_fixture', 'succeeded',
        'published', '{}', 'preview', now());

INSERT INTO sync_runs (id, trigger, state, phase, started_at, finished_at, scope, term,
                       matrices_total, matrices_done, details_total, details_done, details_failed, error_code)
VALUES
    ('74980120-5200-4000-8000-000000000002', 'cron', 'failed', 'matrices',
     now() - interval '2 days', now() - interval '2 days' + interval '8 minutes',
     '{"buildings":["测试教学楼"]}', 'preview', 12, 5, 0, 0, 0, 'upstream:matrix'),
    ('74980120-5200-4000-8000-000000000003', 'cli', 'partial', 'published',
     now() - interval '1 day', now() - interval '1 day' + interval '3 minutes',
     '{"buildings":["测试教学楼"],"allow_partial":true}', 'preview', 1, 1, 100, 92, 8, NULL);

INSERT INTO sync_errors (run_id, phase, campus_id, building_id, week, observation_id, code)
VALUES
    ('74980120-5200-4000-8000-000000000002', 'matrices', 'A', 'B1', 2, NULL, 'upstream:matrix'),
    ('74980120-5200-4000-8000-000000000002', 'matrices', 'A', 'B2', 3, NULL, 'upstream:timeout'),
    ('74980120-5200-4000-8000-000000000003', 'details', 'A', 'B1', 1, 12345, 'details_parse'),
    ('74980120-5200-4000-8000-000000000003', 'details', 'A', 'B2', 1, 67890, 'details_timeout');

INSERT INTO snapshots (id, state, term, mode, first_monday, coverage_start, coverage_end, published_at, details_complete)
SELECT '74980120-5200-4000-8000-000000000001', 'published', 'preview', 'fixture',
       today - (EXTRACT(ISODOW FROM today)::integer - 1), today, today + 7, now(), true
FROM (SELECT (now() AT TIME ZONE 'Asia/Shanghai')::date AS today) AS clock;

INSERT INTO snapshot_rooms (snapshot_id, campus_id, building_id, upstream_id, campus_name, building_name, name)
SELECT '74980120-5200-4000-8000-000000000001', campus_id, building_id,
       'R' || room_number, campus_name, building_name, (room_base + room_number)::text
FROM (VALUES
    ('A', 'B1', '样本校区', '测试教学楼', 100),
    ('A', 'B2', '样本校区', '测试实验楼', 300),
    ('A', 'B3', '样本校区', '测试综合楼', 500),
    ('B', 'B1', '另一校区', '测试教学楼', 200),
    ('B', 'B2', '另一校区', '测试实训楼', 400)
) AS buildings(campus_id, building_id, campus_name, building_name, room_base)
CROSS JOIN generate_series(1, 12) AS room(room_number);

INSERT INTO snapshot_blocks (snapshot_id, weekday, code, sections, start_time, end_time)
SELECT '74980120-5200-4000-8000-000000000001', weekday, code, sections, start_time, end_time
FROM generate_series(1, 7) AS day(weekday)
CROSS JOIN (VALUES
    ('0102', ARRAY[1, 2], '08:00', '09:30'),
    ('030405', ARRAY[3, 4, 5], '10:00', '12:15'),
    ('0607', ARRAY[6, 7], '14:00', '15:30'),
    ('0809', ARRAY[8, 9], '16:00', '17:30'),
    ('101112', ARRAY[10, 11, 12], '19:00', '21:15')
) AS blocks(code, sections, start_time, end_time);

INSERT INTO matrix_jobs (snapshot_id, campus_id, building_id, week, context)
SELECT DISTINCT snapshot_id, campus_id, building_id, week, '{}'::jsonb
FROM snapshot_rooms
CROSS JOIN generate_series(1, 2) AS weeks(week)
WHERE snapshot_id = '74980120-5200-4000-8000-000000000001';

-- Rooms ending in 01–03 are free all day. Mid-range rooms rotate through busy blocks.
-- The last two rooms exercise unknown and missing observations.
WITH cells AS (
    SELECT r.snapshot_id, r.campus_id, r.building_id, r.upstream_id,
           r.name AS room_name, j.id AS matrix_id, s.coverage_start + day_offset AS date, b.weekday, b.code,
           CASE
               WHEN r.upstream_id = 'R11' AND b.code = '030405' THEN '?'
               WHEN r.upstream_id = 'R10' THEN 'Ｊ'
               WHEN r.upstream_id NOT IN ('R1', 'R2', 'R3', 'R11', 'R12')
                    AND (b.sections[1] + r.name::integer + day_offset) % 4 = 0 THEN '◆'
               ELSE ''
           END AS raw
    FROM snapshots s
    JOIN snapshot_rooms r ON r.snapshot_id = s.id
    CROSS JOIN generate_series(0, 7) AS dates(day_offset)
    JOIN matrix_jobs j ON j.snapshot_id = s.id AND j.campus_id = r.campus_id
        AND j.building_id = r.building_id AND j.week = (s.coverage_start + day_offset - s.first_monday) / 7 + 1
    JOIN snapshot_blocks b ON b.snapshot_id = s.id AND b.weekday = EXTRACT(ISODOW FROM s.coverage_start + day_offset)
    WHERE s.id = '74980120-5200-4000-8000-000000000001'
      AND (r.upstream_id <> 'R12' OR b.code <> '030405')
)
INSERT INTO observations (snapshot_id, campus_id, building_id, room_id, matrix_id, date, weekday, block_code, raw, state, detail_state)
SELECT snapshot_id, campus_id, building_id, upstream_id, matrix_id, date, weekday, code, raw,
       CASE raw WHEN '◆' THEN 'teaching' WHEN 'Ｊ' THEN 'borrowed' WHEN '?' THEN 'unknown' ELSE 'free' END,
       CASE
           WHEN raw = '' THEN 'not_applicable'
           WHEN room_name = '106' AND code = '101112' THEN 'unavailable'
           WHEN room_name = '108' AND code = '0809' THEN 'empty'
           ELSE 'ready'
       END
FROM cells;

INSERT INTO cell_details (observation_id, ordinal, fields)
SELECT o.id, 0,
       jsonb_build_object(
           '教室状态', CASE o.state WHEN 'borrowed' THEN '借用' ELSE '正常上课' END,
           '教室', r.building_name || r.name,
           '时间', '合成时间',
           '节次', b.code,
           '周次', '1-16',
           '时间标志', '单双周',
           '备注', '合成备注',
           '申请人', '合成申请人',
           '课程', '合成课程 ' || r.name || ' ' || b.code,
           '任课教师', '合成教师'
       )
FROM observations o
JOIN snapshot_rooms r ON r.snapshot_id = o.snapshot_id AND r.campus_id = o.campus_id
    AND r.building_id = o.building_id AND r.upstream_id = o.room_id
JOIN snapshot_blocks b ON b.snapshot_id = o.snapshot_id AND b.weekday = o.weekday AND b.code = o.block_code
WHERE o.snapshot_id = '74980120-5200-4000-8000-000000000001' AND o.detail_state = 'ready';

INSERT INTO cell_details (observation_id, ordinal, fields)
SELECT o.id, 1,
       jsonb_build_object(
           '教室状态', '正常上课',
           '教室', r.building_name || r.name,
           '周次', '1-5,7-16',
           '时间标志', '双周',
           '课程', '合成课程（双周） ' || r.name || ' ' || b.code,
           '申请人', '合成申请人B',
           '任课教师', '合成教师B'
       )
FROM observations o
JOIN snapshot_rooms r ON r.snapshot_id = o.snapshot_id AND r.campus_id = o.campus_id
    AND r.building_id = o.building_id AND r.upstream_id = o.room_id
JOIN snapshot_blocks b ON b.snapshot_id = o.snapshot_id AND b.weekday = o.weekday AND b.code = o.block_code
WHERE o.snapshot_id = '74980120-5200-4000-8000-000000000001'
  AND o.detail_state = 'ready' AND r.name = '106' AND b.code = '0607';

-- Synthetic recent room searches for the screen query-insights panels.
WITH buildings(campus_id, campus_name, building_id, building_name, searches) AS (
    VALUES
        ('A', '样本校区', 'B1', '测试教学楼', 9),
        ('A', '样本校区', 'B2', '测试实验楼', 6),
        ('A', '样本校区', 'B3', '测试综合楼', 4),
        ('B', '另一校区', 'B1', '测试教学楼', 5),
        ('B', '另一校区', 'B2', '测试实训楼', 3),
        ('A', '样本校区', NULL::text, NULL::text, 5)
)
INSERT INTO room_query_events (
    queried_at, snapshot_id, campus_id, campus_name, building_id, building_name,
    date, weekday, start_block, end_block, start_time, end_time, result_count, has_keyword
)
SELECT now() - make_interval(mins => n * 17),
       '74980120-5200-4000-8000-000000000001',
       campus_id, campus_name, building_id, building_name,
       (now() AT TIME ZONE 'Asia/Shanghai')::date,
       EXTRACT(ISODOW FROM (now() AT TIME ZONE 'Asia/Shanghai'))::smallint,
       CASE n % 3 WHEN 0 THEN '0102' WHEN 1 THEN '030405' ELSE '0607' END,
       CASE n % 3 WHEN 0 THEN '0102' WHEN 1 THEN '030405' ELSE '0607' END,
       CASE n % 3 WHEN 0 THEN '08:00' WHEN 1 THEN '10:00' ELSE '14:00' END,
       CASE n % 3 WHEN 0 THEN '09:30' WHEN 1 THEN '12:15' ELSE '15:30' END,
       12 + n, n % 2 = 0
FROM buildings
CROSS JOIN LATERAL generate_series(1, searches) AS n;

INSERT INTO active_snapshot (snapshot_id) VALUES ('74980120-5200-4000-8000-000000000001');
