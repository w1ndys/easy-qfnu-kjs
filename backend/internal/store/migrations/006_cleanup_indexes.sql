CREATE INDEX observations_snapshot_matrix
    ON observations(snapshot_id, matrix_id);

CREATE INDEX observations_snapshot_weekday_block
    ON observations(snapshot_id, weekday, block_code);
