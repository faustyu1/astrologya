package store

import (
	"context"
	"fmt"
	"time"
)

// staleLock — после этого срока джоба со статусом running считается брошенной
// упавшим процессом и может быть подхвачена заново.
const staleLock = 30 * time.Minute

// ClaimJob атомарно захватывает джобу. Возвращает false, если джоба уже
// выполнена или прямо сейчас выполняется живым процессом.
func (s *Store) ClaimJob(ctx context.Context, key, kind string, runAt time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO jobs (key, kind, run_at, status, attempts, locked_at)
		VALUES ($1, $2, $3, 'running', 1, now())
		ON CONFLICT (key) DO UPDATE SET
			status    = 'running',
			attempts  = jobs.attempts + 1,
			locked_at = now()
		WHERE jobs.status = 'failed'
		   OR (jobs.status = 'running' AND jobs.locked_at < now() - $4::interval)`,
		key, kind, runAt, staleLock.String())
	if err != nil {
		return false, fmt.Errorf("store: claim job: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) FinishJob(ctx context.Context, key string, jobErr error) error {
	status, msg := "done", (*string)(nil)
	if jobErr != nil {
		status = "failed"
		text := jobErr.Error()
		msg = &text
	}

	_, err := s.pool.Exec(ctx,
		`UPDATE jobs SET status = $2, last_error = $3, locked_at = NULL WHERE key = $1`,
		key, status, msg)
	if err != nil {
		return fmt.Errorf("store: finish job: %w", err)
	}
	return nil
}
