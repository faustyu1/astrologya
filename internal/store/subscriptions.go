package store

import (
	"context"
	"fmt"
	"time"
)

// Subscription — активная подписка на утренний личный прогноз.
type Subscription struct {
	ID         int64
	UserID     int64
	TelegramID int64
	ChartID    *int64
	ExpiresAt  time.Time
}

// Subscribe включает подписку до указанного срока. Повторная покупка
// продлевает уже активную, а не заводит вторую: индекс на user_id при
// active это и гарантирует.
func (s *Store) Subscribe(ctx context.Context, userID int64, chartID *int64, until time.Time) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO subscriptions (user_id, chart_id, expires_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id) WHERE active DO UPDATE SET
			chart_id   = EXCLUDED.chart_id,
			expires_at = GREATEST(subscriptions.expires_at, now()) +
			             (EXCLUDED.expires_at - now())
		RETURNING id`,
		userID, chartID, until,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: subscribe: %w", err)
	}
	return id, nil
}

// SubscriptionExpiry возвращает срок активной подписки пользователя.
func (s *Store) SubscriptionExpiry(ctx context.Context, userID int64) (time.Time, error) {
	var until time.Time
	err := s.pool.QueryRow(ctx,
		`SELECT expires_at FROM subscriptions WHERE user_id = $1 AND active`, userID,
	).Scan(&until)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: subscription expiry: %w", err)
	}
	return until, nil
}

// ActiveSubscriptions возвращает подписки, действующие на момент at.
func (s *Store) ActiveSubscriptions(ctx context.Context, at time.Time) ([]Subscription, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.id, s.user_id, u.tg_id, s.chart_id, s.expires_at
		FROM subscriptions s JOIN users u ON u.id = s.user_id
		WHERE s.active AND s.expires_at > $1 AND NOT u.is_banned
		ORDER BY s.id`, at)
	if err != nil {
		return nil, fmt.Errorf("store: active subscriptions: %w", err)
	}
	defer rows.Close()

	var out []Subscription
	for rows.Next() {
		var sub Subscription
		if err := rows.Scan(&sub.ID, &sub.UserID, &sub.TelegramID, &sub.ChartID, &sub.ExpiresAt); err != nil {
			return nil, fmt.Errorf("store: scan subscription: %w", err)
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// DeactivateExpired гасит подписки, срок которых истёк.
func (s *Store) DeactivateExpired(ctx context.Context, at time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE subscriptions SET active = false WHERE active AND expires_at <= $1`, at)
	if err != nil {
		return 0, fmt.Errorf("store: deactivate expired: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// DeactivateUserSubscriptions гасит подписки пользователя — например при
// возврате платежа.
func (s *Store) DeactivateUserSubscriptions(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE subscriptions SET active = false WHERE user_id = $1 AND active`, userID)
	if err != nil {
		return fmt.Errorf("store: deactivate subscriptions: %w", err)
	}
	return nil
}
