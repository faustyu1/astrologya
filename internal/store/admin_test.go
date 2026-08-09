package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStatsCountsOrdersAndStars(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	day := time.Now().Truncate(24 * time.Hour)

	before, err := s.Stats(ctx, day)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	userID, chartID := newUserWithBirth(t, s)
	orderID, err := s.CreateOrder(ctx, userID, "natal", OrderPaid, &chartID, nil, "")
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := s.SavePayment(ctx, Payment{OrderID: orderID, UserID: userID, StarAmount: 150,
		ChargeID: "charge-" + time.Now().Format(time.RFC3339Nano)}); err != nil {
		t.Fatalf("SavePayment: %v", err)
	}

	after, err := s.Stats(ctx, day)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if after.Users != before.Users+1 {
		t.Errorf("users %d -> %d, want +1", before.Users, after.Users)
	}
	if after.Orders != before.Orders+1 {
		t.Errorf("orders %d -> %d, want +1", before.Orders, after.Orders)
	}
	if after.PendingOrders != before.PendingOrders+1 {
		t.Errorf("pending %d -> %d, want +1", before.PendingOrders, after.PendingOrders)
	}
	if after.StarsEarned != before.StarsEarned+150 {
		t.Errorf("stars %d -> %d, want +150", before.StarsEarned, after.StarsEarned)
	}
	if after.Charts != before.Charts+1 {
		t.Errorf("charts %d -> %d, want +1", before.Charts, after.Charts)
	}
}

func TestRecentJobsAndReset(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := "daily:" + time.Now().Format(time.RFC3339Nano)

	if claimed, err := s.ClaimJob(ctx, key, "daily", time.Now()); err != nil || !claimed {
		t.Fatalf("ClaimJob: claimed=%v err=%v", claimed, err)
	}
	if err := s.FinishJob(ctx, key, errors.New("модель молчит")); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}

	jobs, err := s.RecentJobs(ctx, 50)
	if err != nil {
		t.Fatalf("RecentJobs: %v", err)
	}
	var found *Job
	for i, j := range jobs {
		if j.Key == key {
			found = &jobs[i]
			break
		}
	}
	if found == nil {
		t.Fatal("job not listed")
	}
	if found.Status != "failed" || found.LastError == "" {
		t.Errorf("job = %#v, want a failed job with the error kept", *found)
	}

	// Сброс нужен, чтобы пост можно было выпустить заново.
	if err := s.ResetJob(ctx, key); err != nil {
		t.Fatalf("ResetJob: %v", err)
	}
	if claimed, err := s.ClaimJob(ctx, key, "daily", time.Now()); err != nil || !claimed {
		t.Fatalf("after reset claimed=%v err=%v, want a fresh claim", claimed, err)
	}
}

func TestBroadcastSkipsBannedUsers(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	_, tgID := newUser(t, s, "broadcast")

	ids, err := s.AllTelegramIDs(ctx)
	if err != nil {
		t.Fatalf("AllTelegramIDs: %v", err)
	}
	if !contains(ids, tgID) {
		t.Fatal("a fresh user must be in the broadcast list")
	}

	if err := s.BanUser(ctx, tgID, "refund"); err != nil {
		t.Fatalf("BanUser: %v", err)
	}
	ids, err = s.AllTelegramIDs(ctx)
	if err != nil {
		t.Fatalf("AllTelegramIDs: %v", err)
	}
	if contains(ids, tgID) {
		t.Error("a banned user must not receive the broadcast")
	}
}

func contains(ids []int64, want int64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
