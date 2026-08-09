package store

import (
	"context"
	"fmt"
	"time"
)

// Birth — карта рождения пользователя.
type Birth struct {
	ID          int64
	UserID      int64
	BirthDate   time.Time // дата, дата валидна независимо от времени
	TimeUnknown bool
	BirthTime   *time.Time // локальное время рождения; nil если неизвестно
	PlaceName   string
	Lat         float64
	Lon         float64
	TZ          string // IANA, например «Europe/Moscow»
}

// SaveBirth сохраняет карту рождения. Время хранится как TIME; если время
// неизвестно — NULL и time_unknown=true.
func (s *Store) SaveBirth(ctx context.Context, userID int64, b Birth) (int64, error) {
	var birthTime any
	if !b.TimeUnknown && b.BirthTime != nil {
		birthTime = b.BirthTime
	}

	var id int64
	date := b.BirthDate
	err := s.pool.QueryRow(ctx, `
		INSERT INTO birth_charts (user_id, birth_date, birth_time, time_unknown,
		                          place_name, lat, lon, tz)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id`,
		userID, date, birthTime, b.TimeUnknown, b.PlaceName, b.Lat, b.Lon, b.TZ,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: save birth: %w", err)
	}
	return id, nil
}
