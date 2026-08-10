package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Кто инициировал возврат. Различие важно: возврат, о котором попросил сам
// покупатель, закрывает ему доступ, а возврат из админки — жест владельца.
const (
	RefundByAdmin = "admin"
	RefundByUser  = "telegram"
)

// ErrAlreadyRefunded — по этому платежу возврат уже прошёл.
var ErrAlreadyRefunded = errors.New("store: payment already refunded")

// refundedOrderError — пометка на заказе, снятом с очереди возвратом. По ней
// же заказ возвращается в очередь, если возврат не состоялся.
const refundedOrderError = "заказ снят с очереди: возврат звёзд"

// PaymentInfo — платёж для экрана транзакций: всё, что нужно показать одной
// строкой, уже собрано, чтобы админка не ходила в базу за каждым полем.
type PaymentInfo struct {
	ID          int64
	OrderID     int64
	ChargeID    string
	UserID      int64
	TelegramID  int64
	Username    string
	FirstName   string
	ProductCode string
	Stars       int
	Status      string
	RefundedBy  string
	PaidAt      time.Time
}

// Refunded — по платежу прошёл возврат.
func (p PaymentInfo) Refunded() bool { return p.Status == "refunded" }

const paymentColumns = `
	SELECT p.id, p.order_id, p.telegram_payment_charge_id, p.user_id, u.tg_id,
	       COALESCE(u.username, ''), COALESCE(u.first_name, ''), o.product_code,
	       p.stars_amount, p.status, COALESCE(p.refunded_by, ''), p.paid_at
	FROM payments p
	JOIN users u  ON u.id = p.user_id
	JOIN orders o ON o.id = p.order_id`

func scanPayment(row pgx.Row) (PaymentInfo, error) {
	var p PaymentInfo
	err := row.Scan(&p.ID, &p.OrderID, &p.ChargeID, &p.UserID, &p.TelegramID,
		&p.Username, &p.FirstName, &p.ProductCode, &p.Stars, &p.Status,
		&p.RefundedBy, &p.PaidAt)
	return p, err
}

// RecentPayments возвращает платежи, свежие первыми.
func (s *Store) RecentPayments(ctx context.Context, limit, offset int) ([]PaymentInfo, error) {
	rows, err := s.pool.Query(ctx,
		paymentColumns+` ORDER BY p.paid_at DESC, p.id DESC LIMIT $1 OFFSET $2`,
		limit, offset)
	if err != nil {
		return nil, fmt.Errorf("store: recent payments: %w", err)
	}
	defer rows.Close()

	var out []PaymentInfo
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan payment: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountPayments нужен постраничному экрану, чтобы знать, есть ли следующая.
func (s *Store) CountPayments(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM payments`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count payments: %w", err)
	}
	return n, nil
}

// GetPaymentByID возвращает платёж по внутреннему номеру: в кнопку админки
// уезжает именно он, а не длинный идентификатор Telegram.
func (s *Store) GetPaymentByID(ctx context.Context, id int64) (PaymentInfo, error) {
	p, err := scanPayment(s.pool.QueryRow(ctx, paymentColumns+` WHERE p.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentInfo{}, ErrNotFound
	}
	if err != nil {
		return PaymentInfo{}, fmt.Errorf("store: get payment: %w", err)
	}
	return p, nil
}

// MarkPaymentRefunded помечает платёж возвращённым и снимает недоставленный
// заказ с очереди. Пометка ставится до обращения к Bot API: служебное
// сообщение о возврате может прийти раньше, чем вернётся ответ на вызов, и
// увидеть оно должно уже помеченный платёж.
func (s *Store) MarkPaymentRefunded(ctx context.Context, id int64, by string) (PaymentInfo, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PaymentInfo{}, fmt.Errorf("store: mark refunded: %w", err)
	}
	defer tx.Rollback(ctx)

	p, err := scanPayment(tx.QueryRow(ctx, paymentColumns+` WHERE p.id = $1 FOR UPDATE OF p`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentInfo{}, ErrNotFound
	}
	if err != nil {
		return PaymentInfo{}, fmt.Errorf("store: lock payment: %w", err)
	}
	if p.Refunded() {
		return p, ErrAlreadyRefunded
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payments SET status = 'refunded', refunded_at = now(), refunded_by = $2
		WHERE id = $1`, id, by); err != nil {
		return p, fmt.Errorf("store: mark refunded: %w", err)
	}
	if err := cancelOrder(ctx, tx, p.OrderID); err != nil {
		return p, err
	}

	if err := tx.Commit(ctx); err != nil {
		return p, fmt.Errorf("store: mark refunded commit: %w", err)
	}
	p.Status = "refunded"
	p.RefundedBy = by
	return p, nil
}

// RestorePayment отменяет пометку возврата: Bot API мог отказать уже после
// того, как платёж был помечен, и тогда деньги остаются у нас.
func (s *Store) RestorePayment(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: restore payment: %w", err)
	}
	defer tx.Rollback(ctx)

	var orderID int64
	err = tx.QueryRow(ctx, `
		UPDATE payments SET status = 'paid', refunded_at = NULL, refunded_by = NULL
		WHERE id = $1 RETURNING order_id`, id).Scan(&orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("store: restore payment: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE orders SET status = $2, error = NULL
		WHERE id = $1 AND status = $3 AND error = $4`,
		orderID, OrderPaid, OrderFailed, refundedOrderError); err != nil {
		return fmt.Errorf("store: restore order: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: restore payment commit: %w", err)
	}
	return nil
}

// cancelOrder снимает с очереди заказ, за который вернули звёзды: считать
// его после возврата — впустую жечь модель. Доставленный заказ не трогаем.
func cancelOrder(ctx context.Context, tx pgx.Tx, orderID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE orders SET status = $2, error = $3
		WHERE id = $1 AND status = $4`,
		orderID, OrderFailed, refundedOrderError, OrderPaid)
	if err != nil {
		return fmt.Errorf("store: cancel refunded order: %w", err)
	}
	return nil
}
