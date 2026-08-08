package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) GetGeneration(ctx context.Context, cacheKey string) (json.RawMessage, bool, error) {
	var content json.RawMessage
	err := s.pool.QueryRow(ctx,
		`SELECT content FROM generations WHERE cache_key = $1`, cacheKey,
	).Scan(&content)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: get generation: %w", err)
	}
	return content, true, nil
}

func (s *Store) SaveGeneration(ctx context.Context, cacheKey, kind, model string, content json.RawMessage) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO generations (cache_key, kind, model, content)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (cache_key) DO UPDATE SET content = EXCLUDED.content
		RETURNING id`,
		cacheKey, kind, model, content,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: save generation: %w", err)
	}
	return id, nil
}

func (s *Store) CountLLMRequests(ctx context.Context, day time.Time) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(requests, 0) FROM llm_daily WHERE day = $1`, day,
	).Scan(&n)

	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: count llm requests: %w", err)
	}
	return n, nil
}

func (s *Store) IncLLMRequests(ctx context.Context, day time.Time, ok bool) error {
	okInc, failInc := 0, 1
	if ok {
		okInc, failInc = 1, 0
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO llm_daily (day, requests, ok, failed)
		VALUES ($1, 1, $2, $3)
		ON CONFLICT (day) DO UPDATE SET
			requests = llm_daily.requests + 1,
			ok       = llm_daily.ok + EXCLUDED.ok,
			failed   = llm_daily.failed + EXCLUDED.failed`,
		day, okInc, failInc)
	if err != nil {
		return fmt.Errorf("store: inc llm requests: %w", err)
	}
	return nil
}
