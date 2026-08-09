package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNotFound возвращается, когда записи нет.
var ErrNotFound = errors.New("store: not found")

// User — пользователь бота.
type User struct {
	ID              int64
	TelegramID      int64
	Username        string
	FirstName       string
	CreatedAt       time.Time
	IsBanned        bool
	BanReason       string
	FreeTransitUsed bool
}

// CreateUser создаёт пользователя или возвращает существующего по tg_id.
// Идемпотентность нужна: FSM не должен плодить дубли при повторном /start.
func (s *Store) CreateUser(ctx context.Context, tgID int64, username, firstName string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (tg_id, username, first_name)
		VALUES ($1, $2, $3)
		ON CONFLICT (tg_id) DO UPDATE SET
			username = EXCLUDED.username,
			first_name = EXCLUDED.first_name
		RETURNING id`,
		tgID, username, firstName,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: create user: %w", err)
	}
	return id, nil
}

// GetUserByTGID возвращает пользователя по Telegram ID.
func (s *Store) GetUserByTGID(ctx context.Context, tgID int64) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT id, tg_id, COALESCE(username, ''), COALESCE(first_name, ''),
		       created_at, is_banned, COALESCE(ban_reason, ''), free_transit_used
		FROM users WHERE tg_id = $1`,
		tgID,
	).Scan(
		&u.ID, &u.TelegramID, &u.Username, &u.FirstName,
		&u.CreatedAt, &u.IsBanned, &u.BanReason, &u.FreeTransitUsed,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("store: get user: %w", err)
	}
	return u, nil
}

// DeleteUser удаляет пользователя и все его карты рождения каскадом.
func (s *Store) DeleteUser(ctx context.Context, tgID int64) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM users WHERE tg_id = $1`, tgID); err != nil {
		return fmt.Errorf("store: delete user: %w", err)
	}
	return nil
}
