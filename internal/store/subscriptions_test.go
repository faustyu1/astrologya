package store

import (
	"context"
	"testing"
	"time"
)

func TestSubscribeAndListActive(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	until := time.Now().Add(30 * 24 * time.Hour)
	if _, err := s.Subscribe(ctx, userID, &chartID, until); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	subs, err := s.ActiveSubscriptions(ctx, time.Now())
	if err != nil {
		t.Fatalf("ActiveSubscriptions: %v", err)
	}

	var found *Subscription
	for i, sub := range subs {
		if sub.UserID == userID {
			found = &subs[i]
			break
		}
	}
	if found == nil {
		t.Fatal("subscription not listed as active")
	}
	if found.TelegramID == 0 {
		t.Error("subscription must carry the telegram id")
	}
	if found.ChartID == nil || *found.ChartID != chartID {
		t.Errorf("chart id = %v, want %d", found.ChartID, chartID)
	}
}

// Повторная покупка продлевает срок, а не заводит вторую подписку.
func TestSubscribeExtendsInsteadOfDuplicating(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	first, err := s.Subscribe(ctx, userID, &chartID, time.Now().Add(30*24*time.Hour))
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	second, err := s.Subscribe(ctx, userID, &chartID, time.Now().Add(30*24*time.Hour))
	if err != nil {
		t.Fatalf("Subscribe again: %v", err)
	}
	if first != second {
		t.Errorf("ids = %d/%d, want the same subscription", first, second)
	}

	until, err := s.SubscriptionExpiry(ctx, userID)
	if err != nil {
		t.Fatalf("SubscriptionExpiry: %v", err)
	}
	if days := time.Until(until).Hours() / 24; days < 55 {
		t.Errorf("expiry in %.0f days, want about 60 after two purchases", days)
	}
}

func TestExpiredSubscriptionsDropOutOfTheMailing(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	past := time.Now().Add(-time.Hour)
	if _, err := s.Subscribe(ctx, userID, &chartID, past); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	subs, err := s.ActiveSubscriptions(ctx, time.Now())
	if err != nil {
		t.Fatalf("ActiveSubscriptions: %v", err)
	}
	for _, sub := range subs {
		if sub.UserID == userID {
			t.Fatal("expired subscription must not be mailed")
		}
	}

	if _, err := s.DeactivateExpired(ctx, time.Now()); err != nil {
		t.Fatalf("DeactivateExpired: %v", err)
	}
	if _, err := s.SubscriptionExpiry(ctx, userID); err == nil {
		t.Fatal("expired subscription must not stay active")
	}
}

func TestDeactivateUserSubscriptions(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	if _, err := s.Subscribe(ctx, userID, &chartID, time.Now().Add(24*time.Hour)); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if err := s.DeactivateUserSubscriptions(ctx, userID); err != nil {
		t.Fatalf("DeactivateUserSubscriptions: %v", err)
	}

	subs, err := s.ActiveSubscriptions(ctx, time.Now())
	if err != nil {
		t.Fatalf("ActiveSubscriptions: %v", err)
	}
	for _, sub := range subs {
		if sub.UserID == userID {
			t.Fatal("subscription must be off after a refund")
		}
	}
}
