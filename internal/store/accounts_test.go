package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newUser(t *testing.T, s *Store, name string) (userID, tgID int64) {
	t.Helper()
	tgID = time.Now().UnixNano()
	userID, err := s.CreateUser(context.Background(), tgID, name, name)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return userID, tgID
}

// Возврат — это одновременно бан и конец подписки: иначе человек получает
// деньги назад и остаётся с доступом.
func TestRefundBansAndStopsTheSubscription(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	orderID, err := s.CreateOrder(ctx, userID, "natal", OrderPaid, &chartID, nil, "")
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	charge := "charge-" + time.Now().Format(time.RFC3339Nano)
	if err := s.SavePayment(ctx, Payment{OrderID: orderID, UserID: userID,
		ChargeID: charge, StarAmount: 150}); err != nil {
		t.Fatalf("SavePayment: %v", err)
	}
	if _, err := s.Subscribe(ctx, userID, &chartID, time.Now().Add(24*time.Hour)); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	got, err := s.RefundPayment(ctx, charge)
	if err != nil {
		t.Fatalf("RefundPayment: %v", err)
	}
	if got.UserID != userID {
		t.Errorf("refunded user = %d, want %d", got.UserID, userID)
	}
	if got.ByAdmin {
		t.Error("a refund asked for by the buyer is not an admin refund")
	}

	subs, err := s.ActiveSubscriptions(ctx, time.Now())
	if err != nil {
		t.Fatalf("ActiveSubscriptions: %v", err)
	}
	for _, sub := range subs {
		if sub.UserID == userID {
			t.Error("subscription must stop after a refund")
		}
	}
}

func TestRefundOfUnknownPayment(t *testing.T) {
	s := testStore(t)
	if _, err := s.RefundPayment(context.Background(), "no-such-charge"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestBanAndUnban(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	_, tgID := newUser(t, s, "banned")

	if banned, err := s.IsBanned(ctx, tgID); err != nil || banned {
		t.Fatalf("fresh user banned = %v, err = %v", banned, err)
	}
	if err := s.BanUser(ctx, tgID, "spam"); err != nil {
		t.Fatalf("BanUser: %v", err)
	}
	if banned, err := s.IsBanned(ctx, tgID); err != nil || !banned {
		t.Fatalf("banned = %v, err = %v, want true", banned, err)
	}
	if err := s.UnbanUser(ctx, tgID); err != nil {
		t.Fatalf("UnbanUser: %v", err)
	}
	if banned, err := s.IsBanned(ctx, tgID); err != nil || banned {
		t.Fatalf("after unban banned = %v, err = %v", banned, err)
	}
}

func TestIsBannedForUnknownUser(t *testing.T) {
	s := testStore(t)
	banned, err := s.IsBanned(context.Background(), -12345)
	if err != nil {
		t.Fatalf("IsBanned: %v", err)
	}
	if banned {
		t.Error("an unknown user is not banned")
	}
}

func TestReferralRejectsSelfAndRepeats(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	inviter, _ := newUser(t, s, "inviter")
	invitee, _ := newUser(t, s, "invitee")
	other, _ := newUser(t, s, "other")

	if err := s.LinkReferral(ctx, inviter, inviter); !errors.Is(err, ErrSelfReferral) {
		t.Fatalf("self referral err = %v, want ErrSelfReferral", err)
	}
	if err := s.LinkReferral(ctx, inviter, invitee); err != nil {
		t.Fatalf("LinkReferral: %v", err)
	}
	if err := s.LinkReferral(ctx, other, invitee); !errors.Is(err, ErrAlreadyReferred) {
		t.Fatalf("second link err = %v, want ErrAlreadyReferred", err)
	}
}

// Три приглашённых, дошедших до первого заказа, дают бесплатную карту.
func TestThreeReferralsGrantAFreeNatalChart(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	inviter, inviterTg := newUser(t, s, "inviter")

	for i := 1; i <= ReferralsForReward; i++ {
		invitee, _ := newUser(t, s, "invitee")
		if err := s.LinkReferral(ctx, inviter, invitee); err != nil {
			t.Fatalf("LinkReferral: %v", err)
		}

		gotTg, granted, err := s.RewardReferral(ctx, invitee)
		if err != nil {
			t.Fatalf("RewardReferral: %v", err)
		}
		if gotTg != inviterTg {
			t.Errorf("inviter tg = %d, want %d", gotTg, inviterTg)
		}
		if want := i == ReferralsForReward; granted != want {
			t.Errorf("after %d referrals granted = %v, want %v", i, granted, want)
		}

		// Повторный заказ того же человека награду не удваивает.
		if _, granted, err := s.RewardReferral(ctx, invitee); err != nil || granted {
			t.Errorf("second order rewarded again: granted=%v err=%v", granted, err)
		}
	}

	credits, err := s.Credits(ctx, inviter)
	if err != nil {
		t.Fatalf("Credits: %v", err)
	}
	if credits[ReferralRewardProduct] != 1 {
		t.Fatalf("credits = %v, want one natal chart", credits)
	}

	used, err := s.UseCredit(ctx, inviter, ReferralRewardProduct)
	if err != nil || !used {
		t.Fatalf("UseCredit = %v, err = %v", used, err)
	}
	if used, _ := s.UseCredit(ctx, inviter, ReferralRewardProduct); used {
		t.Error("credit spent twice")
	}
}

func TestRewardReferralWithoutInviter(t *testing.T) {
	s := testStore(t)
	userID, _ := newUser(t, s, "lonely")

	_, granted, err := s.RewardReferral(context.Background(), userID)
	if err != nil {
		t.Fatalf("RewardReferral: %v", err)
	}
	if granted {
		t.Error("a user with no inviter must not grant anything")
	}
}
