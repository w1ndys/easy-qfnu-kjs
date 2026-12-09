CREATE TABLE sync_runs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 trigger text NOT NULL,
 state text NOT NULL CHECK(state IN ('running','succeeded','partial','failed','cancelled','interrupted')),
 phase text NOT NULL DEFAULT 'login',
 started_at timestamptz NOT NULL DEFAULT now(),
 finished_at timestamptz,
 cancel_requested boolean NOT NULL DEFAULT false,
 term text,
 calendar jsonb,
 scope jsonb NOT NULL,
 matrices_total integer NOT NULL DEFAULT 0,
 matrices_done integer NOT NULL DEFAULT 0,
 details_total bigint NOT NULL DEFAULT 0,
 details_done bigint NOT NULL DEFAULT 0,
 details_failed bigint NOT NULL DEFAULT 0,
 stats jsonb NOT NULL DEFAULT '{}',
 error_code text
);
CREATE UNIQUE INDEX one_active_run ON sync_runs ((true)) WHERE state='running';
CREATE TABLE snapshots (
 id uuid PRIMARY KEY REFERENCES sync_runs(id),
 state text NOT NULL DEFAULT 'candidate' CHECK(state IN ('candidate','published','superseded')),
 term text NOT NULL,
 mode text NOT NULL,
 first_monday date NOT NULL,
 coverage_start date NOT NULL,
 coverage_end date NOT NULL CHECK(coverage_end>=coverage_start),
 created_at timestamptz NOT NULL DEFAULT now(),
 published_at timestamptz,
 replaced_at timestamptz,
 details_complete boolean NOT NULL DEFAULT false
);
CREATE TABLE active_snapshot (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 snapshot_id uuid NOT NULL REFERENCES snapshots(id)
);
CREATE TABLE snapshot_rooms (
 snapshot_id uuid NOT NULL REFERENCES snapshots(id) ON DELETE CASCADE,
 campus_id text NOT NULL, building_id text NOT NULL, upstream_id text NOT NULL,
 campus_name text NOT NULL, building_name text NOT NULL, name text NOT NULL,
 PRIMARY KEY(snapshot_id,campus_id,building_id,upstream_id)
);
CREATE INDEX room_directory ON snapshot_rooms(snapshot_id,campus_id,building_id,name);
CREATE TABLE snapshot_blocks (
 snapshot_id uuid NOT NULL REFERENCES snapshots(id) ON DELETE CASCADE,
 weekday smallint NOT NULL CHECK(weekday BETWEEN 1 AND 7),
 code text NOT NULL, sections integer[] NOT NULL,
 start_time text NOT NULL,end_time text NOT NULL,
 PRIMARY KEY(snapshot_id,weekday,code)
);
CREATE TABLE matrix_jobs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 snapshot_id uuid NOT NULL REFERENCES snapshots(id) ON DELETE CASCADE,
 campus_id text NOT NULL, building_id text NOT NULL, week integer NOT NULL,
 context jsonb NOT NULL,
 UNIQUE(snapshot_id,campus_id,building_id,week),
 UNIQUE(snapshot_id,id)
);
CREATE TABLE observations (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 snapshot_id uuid NOT NULL,
 campus_id text NOT NULL, building_id text NOT NULL, room_id text NOT NULL,
 matrix_id bigint NOT NULL,
 date date NOT NULL, weekday smallint NOT NULL, block_code text NOT NULL,
 raw text NOT NULL,
 state text NOT NULL CHECK(state IN ('free','teaching','borrowed','locked','exam','fixed_change','temporary_change','cross_mode','compound','unknown')),
 detail_state text NOT NULL CHECK(detail_state IN ('pending','not_applicable','ready','empty','unavailable')),
 UNIQUE(snapshot_id,campus_id,building_id,room_id,date,block_code),
 FOREIGN KEY(snapshot_id,campus_id,building_id,room_id) REFERENCES snapshot_rooms ON DELETE CASCADE,
 FOREIGN KEY(snapshot_id,weekday,block_code) REFERENCES snapshot_blocks ON DELETE CASCADE,
 FOREIGN KEY(snapshot_id,matrix_id) REFERENCES matrix_jobs(snapshot_id,id) ON DELETE CASCADE,
 CHECK ((state='free')=(raw='')),
 CHECK ((state='free')=(detail_state='not_applicable'))
);
CREATE INDEX observation_query ON observations(snapshot_id,date,block_code,campus_id,building_id,room_id);
CREATE INDEX pending_details ON observations(snapshot_id,id) WHERE detail_state='pending';
CREATE TABLE cell_details (
 observation_id bigint NOT NULL REFERENCES observations(id) ON DELETE CASCADE,
 ordinal integer NOT NULL,
 fields jsonb NOT NULL,
 PRIMARY KEY(observation_id,ordinal)
);
CREATE TABLE sync_errors (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 run_id uuid NOT NULL REFERENCES sync_runs(id) ON DELETE CASCADE,
 phase text NOT NULL, campus_id text, building_id text, week integer,
 observation_id bigint,
 code text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX run_errors ON sync_errors(run_id,id);
