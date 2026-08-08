package llm

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type fakeCompleter struct {
	calls int
	resp  Response
	err   error
}

func (f *fakeCompleter) Complete(context.Context, Request) (Response, error) {
	f.calls++
	return f.resp, f.err
}

type fakeCache struct {
	stored   map[string]json.RawMessage
	requests int
}

func newFakeCache() *fakeCache {
	return &fakeCache{stored: map[string]json.RawMessage{}}
}

func (c *fakeCache) GetGeneration(_ context.Context, key string) (json.RawMessage, bool, error) {
	v, ok := c.stored[key]
	return v, ok, nil
}

func (c *fakeCache) SaveGeneration(_ context.Context, key, _, _ string, content json.RawMessage) (int64, error) {
	c.stored[key] = content
	return 1, nil
}

func (c *fakeCache) CountLLMRequests(context.Context, time.Time) (int, error) {
	return c.requests, nil
}

func (c *fakeCache) IncLLMRequests(context.Context, time.Time, bool) error {
	c.requests++
	return nil
}

func TestGuardServesFromCacheWithoutCallingModel(t *testing.T) {
	inner := &fakeCompleter{resp: Response{Content: json.RawMessage(`{"a":1}`), Model: "m"}}
	cache := newFakeCache()
	g := NewGuard(inner, cache, 1000, 0)
	ctx := context.Background()
	req := Request{System: "s", User: "u", CacheKey: "k1"}

	first, err := g.Complete(ctx, req)
	if err != nil {
		t.Fatalf("first Complete: %v", err)
	}
	if first.Cached {
		t.Error("first call must not be reported as cached")
	}

	second, err := g.Complete(ctx, req)
	if err != nil {
		t.Fatalf("second Complete: %v", err)
	}
	if !second.Cached {
		t.Error("second call must be served from cache")
	}
	if inner.calls != 1 {
		t.Errorf("model called %d times, want 1", inner.calls)
	}
	if cache.requests != 1 {
		t.Errorf("daily counter = %d, want 1 — cache hits must not count", cache.requests)
	}
}

func TestGuardEnforcesDailyLimit(t *testing.T) {
	inner := &fakeCompleter{resp: Response{Content: json.RawMessage(`{"a":1}`), Model: "m"}}
	cache := newFakeCache()
	cache.requests = 5
	g := NewGuard(inner, cache, 5, 0)

	_, err := g.Complete(context.Background(), Request{System: "s", User: "u", CacheKey: "k2"})
	if !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v, want ErrDailyLimit", err)
	}
	if inner.calls != 0 {
		t.Errorf("model called %d times, want 0 once the limit is reached", inner.calls)
	}
}

func TestGuardSpacesOutCalls(t *testing.T) {
	inner := &fakeCompleter{resp: Response{Content: json.RawMessage(`{"a":1}`), Model: "m"}}
	g := NewGuard(inner, newFakeCache(), 1000, 50*time.Millisecond)
	ctx := context.Background()

	start := time.Now()
	for i, key := range []string{"a", "b", "c"} {
		if _, err := g.Complete(ctx, Request{System: "s", User: "u", CacheKey: key}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	// Первый вызов идёт сразу, следующие два ждут по интервалу.
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Errorf("three calls took %v, want at least 100ms of spacing", elapsed)
	}
}

func TestGuardCountsFailedCalls(t *testing.T) {
	inner := &fakeCompleter{err: errors.New("boom")}
	cache := newFakeCache()
	g := NewGuard(inner, cache, 1000, 0)

	if _, err := g.Complete(context.Background(), Request{CacheKey: "k3"}); err == nil {
		t.Fatal("expected the inner error to propagate")
	}
	if cache.requests != 1 {
		t.Errorf("daily counter = %d, want 1 — a failed attempt still consumes quota", cache.requests)
	}
}
