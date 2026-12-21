ALTER TABLE sync_runs ADD COLUMN updated_at timestamptz;
UPDATE sync_runs SET updated_at = COALESCE(finished_at, started_at);
ALTER TABLE sync_runs ALTER COLUMN updated_at SET NOT NULL;
ALTER TABLE sync_runs ALTER COLUMN updated_at SET DEFAULT now();
