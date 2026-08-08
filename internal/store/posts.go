package store

import (
	"context"
	"fmt"
	"time"
)

func (s *Store) SavePost(ctx context.Context, kind string, scheduledFor time.Time, messageID int, generationID int64) error {
	// Ноль означает «генерации нет» — например, пост собран резервным
	// шаблоном без обращения к модели. Внешний ключ такую строку отверг бы,
	// поэтому пишем NULL.
	var gen *int64
	if generationID != 0 {
		gen = &generationID
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO posts (kind, scheduled_for, tg_message_id, generation_id)
		VALUES ($1, $2, $3, $4)`,
		kind, scheduledFor, messageID, gen)
	if err != nil {
		return fmt.Errorf("store: save post: %w", err)
	}
	return nil
}
