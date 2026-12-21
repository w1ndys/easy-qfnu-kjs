package store

import (
	"context"
	"encoding/json"
)

func (s *Store) ReadRuntimeSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := s.Pool.Query(ctx, `SELECT key, value FROM runtime_settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make(map[string]json.RawMessage)
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		values[key] = json.RawMessage(value)
	}
	return values, rows.Err()
}

func (s *Store) SaveRuntimeSettings(ctx context.Context, values map[string]any) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	for key, value := range values {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO runtime_settings(key, value, updated_at)
			VALUES($1, $2, now())
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, encoded); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
