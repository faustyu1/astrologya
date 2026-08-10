package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ReferralsForReward — сколько приглашённых, дошедших до первого заказа,
// открывают бесплатную натальную карту (спека §7.3).
const ReferralsForReward = 3

// ReferralRewardProduct — товар, который открывают приглашения.
const ReferralRewardProduct = "natal"

// ErrSelfReferral — попытка пригласить самого себя.
var ErrSelfReferral = errors.New("store: self referral")

// ErrAlreadyReferred — приглашённый уже привязан к кому-то.
var ErrAlreadyReferred = errors.New("store: already referred")

// Refund — итог обработки возврата, о котором сообщил Telegram.
type Refund struct {
	UserID int64
	// ByAdmin — возврат начала админка, платёж помечен ещё до вызова Bot API.
	ByAdmin bool
}

// RefundPayment обрабатывает возврат, о котором пришло служебное сообщение:
// помечает платёж, банит пользователя и гасит его подписку. Всё одной
// транзакцией — половинчатое состояние здесь означало бы, что человек получил
// деньги назад и остался с доступом.
//
// Возврат, начатый из админки, приходит таким же сообщением, но платёж уже
// помечен: тогда ничего не делаем. Вернуть звёзды по своей воле и тут же
// закрыть человеку доступ — не то, чего хотел владелец.
func (s *Store) RefundPayment(ctx context.Context, chargeID string) (Refund, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Refund{}, fmt.Errorf("store: refund: %w", err)
	}
	defer tx.Rollback(ctx)

	var (
		paymentID  int64
		orderID    int64
		userID     int64
		status     string
		refundedBy string
	)
	err = tx.QueryRow(ctx, `
		SELECT id, order_id, user_id, status, COALESCE(refunded_by, '')
		FROM payments WHERE telegram_payment_charge_id = $1 FOR UPDATE`, chargeID,
	).Scan(&paymentID, &orderID, &userID, &status, &refundedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Refund{}, ErrNotFound
	}
	if err != nil {
		return Refund{}, fmt.Errorf("store: lock payment: %w", err)
	}
	if status == "refunded" && refundedBy == RefundByAdmin {
		return Refund{UserID: userID, ByAdmin: true}, nil
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payments SET status = 'refunded', refunded_at = now(), refunded_by = $2
		WHERE id = $1`, paymentID, RefundByUser); err != nil {
		return Refund{}, fmt.Errorf("store: refund payment: %w", err)
	}
	if err := cancelOrder(ctx, tx, orderID); err != nil {
		return Refund{}, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET is_banned = true, ban_reason = 'refund' WHERE id = $1`,
		userID); err != nil {
		return Refund{}, fmt.Errorf("store: ban after refund: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE subscriptions SET active = false WHERE user_id = $1 AND active`,
		userID); err != nil {
		return Refund{}, fmt.Errorf("store: stop subscription after refund: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Refund{}, fmt.Errorf("store: refund commit: %w", err)
	}
	return Refund{UserID: userID}, nil
}

// BanUser закрывает доступ по Telegram ID.
func (s *Store) BanUser(ctx context.Context, tgID int64, reason string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE users SET is_banned = true, ban_reason = $2 WHERE tg_id = $1`, tgID, reason)
	if err != nil {
		return fmt.Errorf("store: ban user: %w", err)
	}
	return nil
}

// UnbanUser возвращает доступ.
func (s *Store) UnbanUser(ctx context.Context, tgID int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE users SET is_banned = false, ban_reason = NULL WHERE tg_id = $1`, tgID)
	if err != nil {
		return fmt.Errorf("store: unban user: %w", err)
	}
	return nil
}

// IsBanned отвечает и про незнакомого пользователя: его просто нет в базе.
func (s *Store) IsBanned(ctx context.Context, tgID int64) (bool, error) {
	var banned bool
	err := s.pool.QueryRow(ctx, `SELECT is_banned FROM users WHERE tg_id = $1`, tgID).Scan(&banned)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: is banned: %w", err)
	}
	return banned, nil
}

// LinkReferral привязывает приглашённого к пригласившему. Самореферал и
// повторная привязка отклоняются: иначе награду можно печатать самому себе.
func (s *Store) LinkReferral(ctx context.Context, inviterID, inviteeID int64) error {
	if inviterID == inviteeID {
		return ErrSelfReferral
	}

	tag, err := s.pool.Exec(ctx, `
		INSERT INTO referrals (inviter_id, invitee_id)
		VALUES ($1, $2)
		ON CONFLICT (invitee_id) DO NOTHING`, inviterID, inviteeID)
	if err != nil {
		return fmt.Errorf("store: link referral: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrAlreadyReferred
	}

	if _, err := s.pool.Exec(ctx,
		`UPDATE users SET referred_by = $2 WHERE id = $1 AND referred_by IS NULL`,
		inviteeID, inviterID); err != nil {
		return fmt.Errorf("store: mark referred by: %w", err)
	}
	return nil
}

// RewardReferral засчитывает первый заказ приглашённого. Каждые три
// засчитанных приглашения дают пригласившему бесплатную натальную карту.
// Возвращает его Telegram ID и признак того, что награда выдана.
func (s *Store) RewardReferral(ctx context.Context, inviteeID int64) (int64, bool, error) {
	var inviterID int64
	err := s.pool.QueryRow(ctx, `
		UPDATE referrals SET rewarded = true
		WHERE invitee_id = $1 AND NOT rewarded
		RETURNING inviter_id`, inviteeID).Scan(&inviterID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil // приглашения нет или оно уже засчитано
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: reward referral: %w", err)
	}

	var count int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM referrals WHERE inviter_id = $1 AND rewarded`,
		inviterID).Scan(&count); err != nil {
		return 0, false, fmt.Errorf("store: count referrals: %w", err)
	}

	var inviterTgID int64
	if err := s.pool.QueryRow(ctx,
		`SELECT tg_id FROM users WHERE id = $1`, inviterID).Scan(&inviterTgID); err != nil {
		return 0, false, fmt.Errorf("store: inviter tg id: %w", err)
	}

	if count%ReferralsForReward != 0 {
		return inviterTgID, false, nil
	}
	// Награда — тот же кредит, что выдаёт промокод: механизм бесплатного
	// товара в боте один.
	if err := grantCredit(ctx, s.pool, inviterID, ReferralRewardProduct, 1); err != nil {
		return 0, false, err
	}
	return inviterTgID, true, nil
}

// BannedUsers возвращает закрытые доступы для экрана банов в админке.
func (s *Store) BannedUsers(ctx context.Context, limit int) ([]User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, tg_id, COALESCE(username, ''), COALESCE(first_name, ''),
		       created_at, is_banned, COALESCE(ban_reason, ''), free_transit_used
		FROM users WHERE is_banned ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: banned users: %w", err)
	}
	defer rows.Close()

	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.TelegramID, &u.Username, &u.FirstName,
			&u.CreatedAt, &u.IsBanned, &u.BanReason, &u.FreeTransitUsed); err != nil {
			return nil, fmt.Errorf("store: scan banned user: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
