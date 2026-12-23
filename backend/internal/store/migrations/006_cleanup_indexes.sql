CREATE INDEX observations_snapshot_matrix
    ON observations(snapshot_id, matrix_id);

CREATE INDEX observations_snapshot_weekday_block
    ON observations(snapshot_id, weekday, block_code);

ALTER TABLE snapshots DROP CONSTRAINT snapshots_state_check;
ALTER TABLE snapshots ADD CONSTRAINT snapshots_state_check
    CHECK (state IN ('candidate', 'deleting', 'published', 'superseded'));
