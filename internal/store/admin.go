package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Stats — сводка для команды /stats.
type Stats struct {
	Users            int
	BannedUsers      int
	Charts           int
	Orders           int
	DeliveredOrders  int
	FailedOrders     int
	PendingOrders    int
	StarsEarned      int
	StarsRefunded    int
	ActiveSubs       int
	LLMRequestsToday int
	LLMFailedToday   int
	PostsToday       int
}

// Stats собирает всё одним запросом на таблицу: цифры нужны вместе, а
// база маленькая — гоняться за оптимизацией здесь не за чем.
func (s *Store) Stats(ctx context.Context, day time.Time) (Stats, error) {
	var st Stats

	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM users),
			(SELECT count(*) FROM users WHERE is_banned),
			(SELECT count(*) FROM birth_charts),
			(SELECT count(*) FROM orders),
			(SELECT count(*) FROM orders WHERE status = 'delivered'),
			(SELECT count(*) FROM orders WHERE status = 'failed'),
			(SELECT count(*) FROM orders WHERE status = 'paid'),
			(SELECT COALESCE(sum(stars_amount), 0) FROM payments WHERE status = 'paid'),
			(SELECT COALESCE(sum(stars_amount), 0) FROM payments WHERE status = 'refunded'),
			(SELECT count(*) FROM subscriptions WHERE active AND expires_at > now()),
			(SELECT count(*) FROM posts WHERE published_at >= $1)`,
		day,
	).Scan(&st.Users, &st.BannedUsers, &st.Charts, &st.Orders, &st.DeliveredOrders,
		&st.FailedOrders, &st.PendingOrders, &st.StarsEarned, &st.StarsRefunded,
		&st.ActiveSubs, &st.PostsToday)
	if err != nil {
		return Stats{}, fmt.Errorf("store: stats: %w", err)
	}

	// Счётчик модели живёт по UTC-суткам — так же, как её лимит.
	err = s.pool.QueryRow(ctx,
		`SELECT COALESCE(requests, 0), COALESCE(failed, 0) FROM llm_daily WHERE day = $1`,
		day.UTC().Truncate(24*time.Hour),
	).Scan(&st.LLMRequestsToday, &st.LLMFailedToday)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil // сегодня модель ещё не звали
	}
	if err != nil {
		return Stats{}, fmt.Errorf("store: llm stats: %w", err)
	}
	return st, nil
}

// Job — строка очереди джоб для /health.
type Job struct {
	Key       string
	Kind      string
	RunAt     time.Time
	Status    string
	Attempts  int
	LastError string
}

// RecentJobs возвращает последние джобы, свежие первыми.
func (s *Store) RecentJobs(ctx context.Context, limit int) ([]Job, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT key, kind, run_at, status, attempts, COALESCE(last_error, '')
		FROM jobs ORDER BY run_at DESC, key DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent jobs: %w", err)
	}
	defer rows.Close()

	var out []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.Key, &j.Kind, &j.RunAt, &j.Status, &j.Attempts, &j.LastError); err != nil {
			return nil, fmt.Errorf("store: scan job: %w", err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// ResetJob снимает отметку выполнения, чтобы пост можно было выпустить
// заново: ключ детерминирован, и без сброса повторная публикация молчит.
func (s *Store) ResetJob(ctx context.Context, key string) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM jobs WHERE key = $1`, key); err != nil {
		return fmt.Errorf("store: reset job: %w", err)
	}
	return nil
}

// AllTelegramIDs возвращает получателей рассылки: всех, кроме забаненных.
func (s *Store) AllTelegramIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT tg_id FROM users WHERE NOT is_banned ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: all telegram ids: %w", err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan telegram id: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
