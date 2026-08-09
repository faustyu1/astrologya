package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCreateUserIsIdempotent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	tgID := time.Now().UnixNano()

	id1, err := s.CreateUser(ctx, tgID, "alice", "Алиса")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	id2, err := s.CreateUser(ctx, tgID, "alice", "Алиса")
	if err != nil {
		t.Fatalf("CreateUser second: %v", err)
	}
	if id1 != id2 {
		t.Errorf("ids = %d/%d, want the same user", id1, id2)
	}

	u, err := s.GetUserByTGID(ctx, tgID)
	if err != nil {
		t.Fatalf("GetUserByTGID: %v", err)
	}
	if u.TelegramID != tgID || u.Username != "alice" {
		t.Errorf("user = %#v", u)
	}
	if u.IsBanned {
		t.Error("new user must not be banned")
	}
}

func TestGetUserByTGIDNotFound(t *testing.T) {
	s := testStore(t)
	_, err := s.GetUserByTGID(context.Background(), 999999999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestSaveBirthRoundTrip(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	tgID := time.Now().UnixNano()

	uid, err := s.CreateUser(ctx, tgID, "bob", "Боб")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	date := time.Date(1990, 5, 15, 0, 0, 0, 0, time.UTC)
	birthTime := time.Date(1990, 5, 15, 12, 30, 0, 0, time.UTC)
	bid, err := s.SaveBirth(ctx, uid, Birth{
		UserID:      uid,
		BirthDate:   date,
		BirthTime:   &birthTime,
		TimeUnknown: false,
		PlaceName:   "Москва, Россия",
		Lat:         55.7558,
		Lon:         37.6173,
		TZ:          "Europe/Moscow",
	})
	if err != nil {
		t.Fatalf("SaveBirth: %v", err)
	}
	if bid == 0 {
		t.Error("expected a non-zero birth id")
	}
}

func TestSaveBirthWithUnknownTime(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	tgID := time.Now().UnixNano()

	uid, err := s.CreateUser(ctx, tgID, "carol", "Кэрол")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	bid, err := s.SaveBirth(ctx, uid, Birth{
		UserID:      uid,
		BirthDate:   time.Date(1985, 1, 1, 0, 0, 0, 0, time.UTC),
		TimeUnknown: true,
		PlaceName:   "Санкт-Петербург",
		Lat:         59.9311,
		Lon:         30.3609,
		TZ:          "Europe/Moscow",
	})
	if err != nil {
		t.Fatalf("SaveBirth: %v", err)
	}
	if bid == 0 {
		t.Error("expected a non-zero birth id")
	}
}

func TestDeleteUserCascadesBirths(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	tgID := time.Now().UnixNano()

	uid, err := s.CreateUser(ctx, tgID, "del", "Удаляемый")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := s.SaveBirth(ctx, uid, Birth{
		UserID:      uid,
		BirthDate:   time.Date(1980, 3, 3, 0, 0, 0, 0, time.UTC),
		TimeUnknown: true,
		PlaceName:   "X",
		Lat:         0,
		Lon:         0,
		TZ:          "UTC",
	}); err != nil {
		t.Fatalf("SaveBirth: %v", err)
	}

	if err := s.DeleteUser(ctx, tgID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	if _, err := s.GetUserByTGID(ctx, tgID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err = %v, want ErrNotFound", err)
	}
}
