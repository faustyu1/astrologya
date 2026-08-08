package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	s, err := New(ctx, dsn)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestGenerationCacheRoundTrip(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := "test-" + time.Now().Format(time.RFC3339Nano)

	if _, found, err := s.GetGeneration(ctx, key); err != nil || found {
		t.Fatalf("GetGeneration on empty cache: found=%v err=%v", found, err)
	}

	want := json.RawMessage(`{"general":"текст"}`)
	if _, err := s.SaveGeneration(ctx, key, "daily", "m/x:free", want); err != nil {
		t.Fatalf("SaveGeneration: %v", err)
	}

	got, found, err := s.GetGeneration(ctx, key)
	if err != nil || !found {
		t.Fatalf("GetGeneration after save: found=%v err=%v", found, err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if decoded["general"] != "текст" {
		t.Errorf("content = %#v, want general=текст", decoded)
	}
}

func TestClaimJobIsIdempotent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := "daily:" + time.Now().Format(time.RFC3339Nano)

	claimed, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil || !claimed {
		t.Fatalf("first ClaimJob: claimed=%v err=%v", claimed, err)
	}

	again, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil {
		t.Fatalf("second ClaimJob: %v", err)
	}
	if again {
		t.Fatal("second ClaimJob must not claim an already running job")
	}

	if err := s.FinishJob(ctx, key, nil); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}

	afterDone, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil {
		t.Fatalf("ClaimJob after done: %v", err)
	}
	if afterDone {
		t.Fatal("a completed job must never be claimed again")
	}
}

func TestFailedJobCanBeRetried(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := "daily-fail:" + time.Now().Format(time.RFC3339Nano)

	if _, err := s.ClaimJob(ctx, key, "daily", time.Now()); err != nil {
		t.Fatalf("ClaimJob: %v", err)
	}
	if err := s.FinishJob(ctx, key, errors.New("llm down")); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}

	retried, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil {
		t.Fatalf("ClaimJob after failure: %v", err)
	}
	if !retried {
		t.Fatal("a failed job must be claimable again")
	}
}

func TestSavePostWithAndWithoutGeneration(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Now()

	// Резервный пост собирается без обращения к модели, генерации нет.
	if err := s.SavePost(ctx, "daily", now, 101, 0); err != nil {
		t.Fatalf("SavePost without generation: %v", err)
	}

	key := "post-gen-" + now.Format(time.RFC3339Nano)
	id, err := s.SaveGeneration(ctx, key, "daily", "m/x:free", json.RawMessage(`{"a":1}`))
	if err != nil {
		t.Fatalf("SaveGeneration: %v", err)
	}
	if err := s.SavePost(ctx, "daily", now, 102, id); err != nil {
		t.Fatalf("SavePost with generation: %v", err)
	}
}

func TestLLMDailyCounter(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	day := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

	before, err := s.CountLLMRequests(ctx, day)
	if err != nil {
		t.Fatalf("CountLLMRequests: %v", err)
	}
	if err := s.IncLLMRequests(ctx, day, true); err != nil {
		t.Fatalf("IncLLMRequests: %v", err)
	}
	after, err := s.CountLLMRequests(ctx, day)
	if err != nil {
		t.Fatalf("CountLLMRequests: %v", err)
	}
	if after != before+1 {
		t.Errorf("counter = %d, want %d", after, before+1)
	}
}
