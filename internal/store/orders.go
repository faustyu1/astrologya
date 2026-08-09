package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Статусы заказа. Бесплатный товар создаётся сразу оплаченным: платить
// нечего, а очередь исполнения читает именно оплаченные.
const (
	OrderNew       = "new"
	OrderPaid      = "paid"
	OrderDelivered = "delivered"
	OrderFailed    = "failed"
)

// Order — заказ разбора.
type Order struct {
	ID             int64
	UserID         int64
	TelegramID     int64 // tg_id владельца, чтобы воркеру не ходить в users
	ProductCode    string
	Status         string
	ChartID        *int64
	PartnerChartID *int64
	Payload        string // произвольные данные товара, например текст вопроса
	CreatedAt      time.Time
}

// Payment — успешный платёж звёздами.
type Payment struct {
	OrderID    int64
	UserID     int64
	ChargeID   string
	StarAmount int
}

// CreateOrder создаёт заказ. status задаётся явно: бесплатный товар сразу
// попадает в очередь, платный ждёт successful_payment.
func (s *Store) CreateOrder(ctx context.Context, userID int64, code, status string,
	chartID, partnerChartID *int64, payload string,
) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO orders (user_id, product_code, status, chart_id, partner_chart_id, payload)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`,
		userID, code, status, chartID, partnerChartID, payload,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: create order: %w", err)
	}
	return id, nil
}

// GetOrder возвращает заказ вместе с Telegram ID владельца.
func (s *Store) GetOrder(ctx context.Context, id int64) (Order, error) {
	var o Order
	err := s.pool.QueryRow(ctx, `
		SELECT o.id, o.user_id, u.tg_id, o.product_code, o.status,
		       o.chart_id, o.partner_chart_id, COALESCE(o.payload, ''), o.created_at
		FROM orders o JOIN users u ON u.id = o.user_id
		WHERE o.id = $1`, id,
	).Scan(&o.ID, &o.UserID, &o.TelegramID, &o.ProductCode, &o.Status,
		&o.ChartID, &o.PartnerChartID, &o.Payload, &o.CreatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("store: get order: %w", err)
	}
	return o, nil
}

// PendingOrders возвращает оплаченные, но ещё не доставленные заказы —
// старые первыми. Упавший процесс ничего не теряет: заказ остаётся в
// таблице до доставки.
func (s *Store) PendingOrders(ctx context.Context, limit int) ([]Order, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT o.id, o.user_id, u.tg_id, o.product_code, o.status,
		       o.chart_id, o.partner_chart_id, COALESCE(o.payload, ''), o.created_at
		FROM orders o JOIN users u ON u.id = o.user_id
		WHERE o.status = $1
		ORDER BY o.created_at
		LIMIT $2`, OrderPaid, limit)
	if err != nil {
		return nil, fmt.Errorf("store: pending orders: %w", err)
	}
	defer rows.Close()

	var out []Order
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.UserID, &o.TelegramID, &o.ProductCode, &o.Status,
			&o.ChartID, &o.PartnerChartID, &o.Payload, &o.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan order: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) setOrderStatus(ctx context.Context, id int64, status string, orderErr error) error {
	var msg *string
	if orderErr != nil {
		text := orderErr.Error()
		msg = &text
	}
	var delivered *time.Time
	if status == OrderDelivered {
		now := time.Now()
		delivered = &now
	}

	_, err := s.pool.Exec(ctx,
		`UPDATE orders SET status = $2, error = $3, delivered_at = $4 WHERE id = $1`,
		id, status, msg, delivered)
	if err != nil {
		return fmt.Errorf("store: set order status: %w", err)
	}
	return nil
}

func (s *Store) MarkOrderPaid(ctx context.Context, id int64) error {
	return s.setOrderStatus(ctx, id, OrderPaid, nil)
}

func (s *Store) MarkOrderDelivered(ctx context.Context, id int64) error {
	return s.setOrderStatus(ctx, id, OrderDelivered, nil)
}

func (s *Store) MarkOrderFailed(ctx context.Context, id int64, orderErr error) error {
	return s.setOrderStatus(ctx, id, OrderFailed, orderErr)
}

// SavePayment фиксирует успешный платёж. Идентификатор платежа Telegram
// уникален, поэтому повторный апдейт не создаёт вторую запись.
func (s *Store) SavePayment(ctx context.Context, p Payment) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO payments (order_id, user_id, telegram_payment_charge_id, stars_amount)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (telegram_payment_charge_id) DO NOTHING`,
		p.OrderID, p.UserID, p.ChargeID, p.StarAmount)
	if err != nil {
		return fmt.Errorf("store: save payment: %w", err)
	}
	return nil
}

// LatestBirth возвращает последнюю сохранённую карту рождения пользователя.
func (s *Store) LatestBirth(ctx context.Context, userID int64) (Birth, error) {
	var b Birth
	var birthTime *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, birth_date, birth_time, time_unknown,
		       place_name, lat, lon, tz
		FROM birth_charts WHERE user_id = $1
		ORDER BY created_at DESC, id DESC LIMIT 1`, userID,
	).Scan(&b.ID, &b.UserID, &b.BirthDate, &birthTime, &b.TimeUnknown,
		&b.PlaceName, &b.Lat, &b.Lon, &b.TZ)

	if errors.Is(err, pgx.ErrNoRows) {
		return Birth{}, ErrNotFound
	}
	if err != nil {
		return Birth{}, fmt.Errorf("store: latest birth: %w", err)
	}
	b.BirthTime = birthTime
	return b, nil
}

// GetBirth возвращает карту рождения по идентификатору.
func (s *Store) GetBirth(ctx context.Context, id int64) (Birth, error) {
	var b Birth
	var birthTime *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, birth_date, birth_time, time_unknown,
		       place_name, lat, lon, tz
		FROM birth_charts WHERE id = $1`, id,
	).Scan(&b.ID, &b.UserID, &b.BirthDate, &birthTime, &b.TimeUnknown,
		&b.PlaceName, &b.Lat, &b.Lon, &b.TZ)

	if errors.Is(err, pgx.ErrNoRows) {
		return Birth{}, ErrNotFound
	}
	if err != nil {
		return Birth{}, fmt.Errorf("store: get birth: %w", err)
	}
	b.BirthTime = birthTime
	return b, nil
}

// LatestCharts возвращает id карт рождения пользователя, новые первыми.
// Совместимость берёт две последние: свою и партнёрскую.
func (s *Store) LatestCharts(ctx context.Context, userID int64, limit int) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id FROM birth_charts WHERE user_id = $1
		ORDER BY created_at DESC, id DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: latest charts: %w", err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan chart id: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// FreeTransitUsed сообщает, потрачен ли бесплатный прогноз.
func (s *Store) FreeTransitUsed(ctx context.Context, userID int64) (bool, error) {
	var used bool
	err := s.pool.QueryRow(ctx,
		`SELECT free_transit_used FROM users WHERE id = $1`, userID).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("store: free transit used: %w", err)
	}
	return used, nil
}

// MarkFreeTransitUsed закрывает бесплатный прогноз: он даётся один раз.
func (s *Store) MarkFreeTransitUsed(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE users SET free_transit_used = true WHERE id = $1`, userID)
	if err != nil {
		return fmt.Errorf("store: mark free transit used: %w", err)
	}
	return nil
}
