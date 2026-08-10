package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Отказы промокода. Каждый — отдельная причина: человеку нужно понимать,
// код не существует, кончился или он уже им пользовался.
var (
	ErrPromoUnknown   = errors.New("store: promo unknown")
	ErrPromoDisabled  = errors.New("store: promo disabled")
	ErrPromoExhausted = errors.New("store: promo exhausted")
	ErrPromoUsed      = errors.New("store: promo already used")
	ErrPromoExists    = errors.New("store: promo already exists")
)

// Promo — промокод на бесплатный товар.
type Promo struct {
	Code        string
	ProductCode string
	// MaxUses — сколько раз кодом можно воспользоваться; 0 — без ограничения.
	MaxUses   int
	Used      int
	Active    bool
	CreatedAt time.Time
}

// Left — сколько активаций осталось. У безлимитного кода остатка нет.
func (p Promo) Left() (int, bool) {
	if p.MaxUses == 0 {
		return 0, false
	}
	left := p.MaxUses - p.Used
	if left < 0 {
		return 0, true
	}
	return left, true
}

// NormalizePromoCode приводит код к виду, в котором он лежит в базе: регистр
// и пробелы не должны решать, работает ссылка или нет.
func NormalizePromoCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// CreatePromo заводит код на товар. Повтор кода — отказ, а не тихая перезапись:
// иначе раздача старого кода незаметно превратилась бы в раздачу нового товара.
func (s *Store) CreatePromo(ctx context.Context, code, productCode string, maxUses int) (Promo, error) {
	code = NormalizePromoCode(code)
	if code == "" {
		return Promo{}, ErrPromoUnknown
	}

	tag, err := s.pool.Exec(ctx, `
		INSERT INTO promo_codes (code, product_code, max_uses)
		VALUES ($1, $2, $3)
		ON CONFLICT (code) DO NOTHING`, code, productCode, maxUses)
	if err != nil {
		return Promo{}, fmt.Errorf("store: create promo: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Promo{}, ErrPromoExists
	}
	return s.GetPromo(ctx, code)
}

// GetPromo возвращает код целиком.
func (s *Store) GetPromo(ctx context.Context, code string) (Promo, error) {
	var p Promo
	err := s.pool.QueryRow(ctx, `
		SELECT code, product_code, max_uses, used, active, created_at
		FROM promo_codes WHERE code = $1`, NormalizePromoCode(code),
	).Scan(&p.Code, &p.ProductCode, &p.MaxUses, &p.Used, &p.Active, &p.CreatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return Promo{}, ErrPromoUnknown
	}
	if err != nil {
		return Promo{}, fmt.Errorf("store: get promo: %w", err)
	}
	return p, nil
}

// ListPromos возвращает коды, свежие первыми.
func (s *Store) ListPromos(ctx context.Context, limit int) ([]Promo, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT code, product_code, max_uses, used, active, created_at
		FROM promo_codes ORDER BY created_at DESC, code LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list promos: %w", err)
	}
	defer rows.Close()

	var out []Promo
	for rows.Next() {
		var p Promo
		if err := rows.Scan(&p.Code, &p.ProductCode, &p.MaxUses, &p.Used,
			&p.Active, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan promo: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetPromoActive включает или выключает код. Выключенный код остаётся в базе:
// по нему видно, сколько людей успело прийти.
func (s *Store) SetPromoActive(ctx context.Context, code string, active bool) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE promo_codes SET active = $2 WHERE code = $1`,
		NormalizePromoCode(code), active)
	if err != nil {
		return fmt.Errorf("store: set promo active: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrPromoUnknown
	}
	return nil
}

// RedeemPromo засчитывает активацию и начисляет кредит — всё одной
// транзакцией под блокировкой строки кода: две одновременные активации
// последнего места не должны обе оказаться удачными.
func (s *Store) RedeemPromo(ctx context.Context, code string, userID int64) (Promo, error) {
	code = NormalizePromoCode(code)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Promo{}, fmt.Errorf("store: redeem promo: %w", err)
	}
	defer tx.Rollback(ctx)

	var p Promo
	err = tx.QueryRow(ctx, `
		SELECT code, product_code, max_uses, used, active, created_at
		FROM promo_codes WHERE code = $1 FOR UPDATE`, code,
	).Scan(&p.Code, &p.ProductCode, &p.MaxUses, &p.Used, &p.Active, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Promo{}, ErrPromoUnknown
	}
	if err != nil {
		return Promo{}, fmt.Errorf("store: lock promo: %w", err)
	}

	if !p.Active {
		return p, ErrPromoDisabled
	}
	if p.MaxUses > 0 && p.Used >= p.MaxUses {
		return p, ErrPromoExhausted
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO promo_redemptions (code, user_id) VALUES ($1, $2)
		ON CONFLICT (code, user_id) DO NOTHING`, code, userID)
	if err != nil {
		return p, fmt.Errorf("store: redeem promo: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return p, ErrPromoUsed
	}

	if _, err := tx.Exec(ctx,
		`UPDATE promo_codes SET used = used + 1 WHERE code = $1`, code); err != nil {
		return p, fmt.Errorf("store: count promo use: %w", err)
	}
	if err := grantCredit(ctx, tx, userID, p.ProductCode, 1); err != nil {
		return p, err
	}

	if err := tx.Commit(ctx); err != nil {
		return p, fmt.Errorf("store: redeem promo commit: %w", err)
	}
	p.Used++
	return p, nil
}

// GrantCredit начисляет бесплатные товары человеку.
func (s *Store) GrantCredit(ctx context.Context, userID int64, productCode string, n int) error {
	return grantCredit(ctx, s.pool, userID, productCode, n)
}

// execer — общий знаменатель пула и транзакции: кредит начисляется и сам по
// себе (награда за приглашение), и внутри активации промокода.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func grantCredit(ctx context.Context, db execer, userID int64, productCode string, n int) error {
	_, err := db.Exec(ctx, `
		INSERT INTO product_credits (user_id, product_code, amount)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, product_code)
		DO UPDATE SET amount = product_credits.amount + EXCLUDED.amount`,
		userID, productCode, n)
	if err != nil {
		return fmt.Errorf("store: grant credit: %w", err)
	}
	return nil
}

// UseCredit тратит один кредит на товар, если он есть.
func (s *Store) UseCredit(ctx context.Context, userID int64, productCode string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE product_credits SET amount = amount - 1
		WHERE user_id = $1 AND product_code = $2 AND amount > 0`, userID, productCode)
	if err != nil {
		return false, fmt.Errorf("store: use credit: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// Credits возвращает ненулевые кредиты человека по кодам товаров.
func (s *Store) Credits(ctx context.Context, userID int64) (map[string]int, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT product_code, amount FROM product_credits WHERE user_id = $1 AND amount > 0`,
		userID)
	if err != nil {
		return nil, fmt.Errorf("store: credits: %w", err)
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var code string
		var amount int
		if err := rows.Scan(&code, &amount); err != nil {
			return nil, fmt.Errorf("store: scan credit: %w", err)
		}
		out[code] = amount
	}
	return out, rows.Err()
}
