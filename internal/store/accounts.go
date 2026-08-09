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

// ErrSelfReferral — попытка пригласить самого себя.
var ErrSelfReferral = errors.New("store: self referral")

// ErrAlreadyReferred — приглашённый уже привязан к кому-то.
var ErrAlreadyReferred = errors.New("store: already referred")

// RefundPayment обрабатывает возврат: помечает платёж, банит пользователя и
// гасит его подписку. Всё одной транзакцией — половинчатое состояние здесь
// означало бы, что человек получил деньги назад и остался с доступом.
func (s *Store) RefundPayment(ctx context.Context, chargeID string) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: refund: %w", err)
	}
	defer tx.Rollback(ctx)

	var userID int64
	err = tx.QueryRow(ctx, `
		UPDATE payments SET status = 'refunded', refunded_at = now()
		WHERE telegram_payment_charge_id = $1
		RETURNING user_id`, chargeID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("store: refund payment: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`UPDATE users SET is_banned = true, ban_reason = 'refund' WHERE id = $1`,
		userID); err != nil {
		return 0, fmt.Errorf("store: ban after refund: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE subscriptions SET active = false WHERE user_id = $1 AND active`,
		userID); err != nil {
		return 0, fmt.Errorf("store: stop subscription after refund: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("store: refund commit: %w", err)
	}
	return userID, nil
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
	if _, err := s.pool.Exec(ctx,
		`UPDATE users SET free_natal_credits = free_natal_credits + 1 WHERE id = $1`,
		inviterID); err != nil {
		return 0, false, fmt.Errorf("store: grant natal credit: %w", err)
	}
	return inviterTgID, true, nil
}

// UseFreeNatalCredit тратит один кредит, если он есть.
func (s *Store) UseFreeNatalCredit(ctx context.Context, userID int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE users SET free_natal_credits = free_natal_credits - 1
		WHERE id = $1 AND free_natal_credits > 0`, userID)
	if err != nil {
		return false, fmt.Errorf("store: use natal credit: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// FreeNatalCredits показывает, сколько бесплатных карт накоплено.
func (s *Store) FreeNatalCredits(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT free_natal_credits FROM users WHERE id = $1`, userID).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("store: free natal credits: %w", err)
	}
	return n, nil
}
