CREATE TABLE room_query_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    queried_at timestamptz NOT NULL DEFAULT now(),
    snapshot_id uuid NOT NULL,
    campus_id text NOT NULL,
    campus_name text NOT NULL,
    building_id text,
    building_name text,
    date date NOT NULL,
    weekday smallint NOT NULL CHECK (weekday BETWEEN 1 AND 7),
    start_block text NOT NULL,
    end_block text NOT NULL,
    start_time text NOT NULL,
    end_time text NOT NULL,
    result_count bigint NOT NULL CHECK (result_count >= 0),
    has_keyword boolean NOT NULL DEFAULT false,
    CHECK ((building_id IS NULL) = (building_name IS NULL))
);

CREATE INDEX room_query_events_time ON room_query_events(queried_at DESC);
CREATE INDEX room_query_events_building
    ON room_query_events(queried_at DESC, campus_id, building_id)
    WHERE building_id IS NOT NULL;
CREATE INDEX room_query_events_time_range
    ON room_query_events(queried_at DESC, start_time, end_time);
