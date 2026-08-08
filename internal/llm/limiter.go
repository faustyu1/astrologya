package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrDailyLimit возвращается, когда суточная квота OpenRouter исчерпана.
var ErrDailyLimit = errors.New("llm: daily request limit reached")

// MinInterval — бесплатные модели ограничены 20 запросами в минуту.
// Три секунды между вызовами держат нас гарантированно ниже потолка.
const MinInterval = 3 * time.Second

type Cache interface {
	GetGeneration(ctx context.Context, key string) (json.RawMessage, bool, error)
	SaveGeneration(ctx context.Context, key, kind, model string, content json.RawMessage) (int64, error)
	CountLLMRequests(ctx context.Context, day time.Time) (int, error)
	IncLLMRequests(ctx context.Context, day time.Time, ok bool) error
}

// Guard оборачивает Completer кэшем и лимитами. Кэш проверяется до квоты:
// повторная генерация того же дня ничего не стоит.
type Guard struct {
	inner       Completer
	cache       Cache
	dailyLimit  int
	minInterval time.Duration

	mu       sync.Mutex
	lastCall time.Time
}

func NewGuard(inner Completer, cache Cache, dailyLimit int, minInterval time.Duration) *Guard {
	return &Guard{inner: inner, cache: cache, dailyLimit: dailyLimit, minInterval: minInterval}
}

func (g *Guard) Complete(ctx context.Context, r Request) (Response, error) {
	if r.CacheKey != "" {
		if content, found, err := g.cache.GetGeneration(ctx, r.CacheKey); err != nil {
			return Response{}, err
		} else if found {
			return Response{Content: content, Cached: true}, nil
		}
	}

	day := time.Now().UTC().Truncate(24 * time.Hour)
	used, err := g.cache.CountLLMRequests(ctx, day)
	if err != nil {
		return Response{}, err
	}
	if used >= g.dailyLimit {
		return Response{}, fmt.Errorf("%w: %d/%d", ErrDailyLimit, used, g.dailyLimit)
	}
	if used*10 >= g.dailyLimit*8 {
		slog.Warn("llm daily quota nearly exhausted", "used", used, "limit", g.dailyLimit)
	}

	if err := g.wait(ctx); err != nil {
		return Response{}, err
	}

	resp, callErr := g.inner.Complete(ctx, r)
	if err := g.cache.IncLLMRequests(ctx, day, callErr == nil); err != nil {
		slog.Error("llm counter update failed", "err", err)
	}
	if callErr != nil {
		return Response{}, callErr
	}

	if r.CacheKey != "" {
		if _, err := g.cache.SaveGeneration(ctx, r.CacheKey, "", resp.Model, resp.Content); err != nil {
			slog.Error("llm cache write failed", "err", err)
		}
	}
	return resp, nil
}

// wait разносит вызовы во времени, чтобы не упереться в минутный лимит.
func (g *Guard) wait(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.minInterval <= 0 {
		g.lastCall = time.Now()
		return nil
	}

	if delay := g.minInterval - time.Since(g.lastCall); delay > 0 && !g.lastCall.IsZero() {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	g.lastCall = time.Now()
	return nil
}

var _ Completer = (*Guard)(nil)
