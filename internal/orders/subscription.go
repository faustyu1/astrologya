package orders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/render"
	"github.com/faustyu/astrologya/internal/store"
)

// SubscriptionDays — срок подписки из каталога (спека §7).
const SubscriptionDays = 30

// Subscriptions — та часть хранилища, которая нужна утренней рассылке.
type Subscriptions interface {
	ActiveSubscriptions(ctx context.Context, at time.Time) ([]store.Subscription, error)
	DeactivateExpired(ctx context.Context, at time.Time) (int, error)
	GetBirth(ctx context.Context, id int64) (store.Birth, error)
	LatestBirth(ctx context.Context, userID int64) (store.Birth, error)
}

// JobGuard даёт рассылке ту же защиту от дублей, что и постам канала.
type JobGuard interface {
	ClaimJob(ctx context.Context, key, kind string, runAt time.Time) (bool, error)
	FinishJob(ctx context.Context, key string, jobErr error) error
}

// Subscriber рассылает подписчикам личный прогноз на день.
type Subscriber struct {
	charts Charts
	texts  Texts
	subs   Subscriptions
	jobs   JobGuard
	sender Sender
	emoji  *render.EmojiRenderer
	alert  AlertFunc
	tz     *time.Location
}

func NewSubscriber(charts Charts, texts Texts, subs Subscriptions, jobs JobGuard,
	sender Sender, emoji *render.EmojiRenderer, alert AlertFunc, tz *time.Location,
) *Subscriber {
	return &Subscriber{charts: charts, texts: texts, subs: subs, jobs: jobs,
		sender: sender, emoji: emoji, alert: alert, tz: tz}
}

// SendDaily рассылает прогноз на указанные сутки. Ключ джобы детерминирован,
// поэтому рестарт процесса не рассылает второй раз.
func (s *Subscriber) SendDaily(ctx context.Context, date time.Time) error {
	day := date.Truncate(24 * time.Hour)
	key := "sub_daily:" + day.Format("2006-01-02")

	claimed, err := s.jobs.ClaimJob(ctx, key, "sub_daily", day)
	if err != nil {
		return err
	}
	if !claimed {
		slog.Info("subscription mailing already handled", "key", key)
		return nil
	}

	err = s.send(ctx, day)
	if finErr := s.jobs.FinishJob(ctx, key, err); finErr != nil {
		slog.Error("finish subscription job failed", "key", key, "err", finErr)
	}
	return err
}

func (s *Subscriber) send(ctx context.Context, day time.Time) error {
	if n, err := s.subs.DeactivateExpired(ctx, day); err != nil {
		slog.Error("deactivating expired subscriptions failed", "err", err)
	} else if n > 0 {
		slog.Info("subscriptions expired", "count", n)
	}

	active, err := s.subs.ActiveSubscriptions(ctx, day)
	if err != nil {
		return err
	}

	// Сбой у одного подписчика не должен обрывать рассылку остальным.
	var failures []error
	for _, sub := range active {
		if err := s.sendOne(ctx, sub, day); err != nil {
			slog.Error("personal horoscope failed",
				"subscription_id", sub.ID, "user_id", sub.UserID, "err", err)
			s.alert(fmt.Sprintf("Личный прогноз для подписки #%d не ушёл: %v", sub.ID, err))
			failures = append(failures, err)
		}
	}

	slog.Info("subscription mailing done",
		"date", day.Format("2006-01-02"), "sent", len(active)-len(failures), "failed", len(failures))
	return errors.Join(failures...)
}

func (s *Subscriber) sendOne(ctx context.Context, sub store.Subscription, day time.Time) error {
	birth, err := s.birthFor(ctx, sub)
	if err != nil {
		return err
	}

	moment, loc, err := BirthMoment(birth)
	if err != nil {
		return err
	}
	natal, err := s.charts.NatalChart(moment, loc, birth.TimeUnknown)
	if err != nil {
		return fmt.Errorf("orders: natal chart: %w", err)
	}

	transits, err := s.charts.TransitsTo(natal, day, day.Add(24*time.Hour))
	if err != nil {
		return fmt.Errorf("orders: transits: %w", err)
	}

	facts := content.BirthFacts{
		Date:        moment.In(loc.TZ),
		TimeUnknown: birth.TimeUnknown,
		Place:       birth.PlaceName,
		TZ:          birth.TZ,
	}
	req := DailyPersonalRequest(facts, natal, transits, day, s.tz)

	analysis, err := s.texts.Analysis(ctx, req)
	if err != nil {
		slog.Warn("personal horoscope generation failed; sending the calculation",
			"subscription_id", sub.ID, "err", err)
		analysis = content.FallbackAnalysis(req)
	}

	parts, err := render.RenderAnalysis(analysis, s.emoji)
	if err != nil {
		return fmt.Errorf("orders: render: %w", err)
	}
	for _, part := range parts {
		if _, err := s.sender.SendHTML(ctx, fmt.Sprintf("%d", sub.TelegramID), part); err != nil {
			return fmt.Errorf("orders: send: %w", err)
		}
	}
	return nil
}

func (s *Subscriber) birthFor(ctx context.Context, sub store.Subscription) (store.Birth, error) {
	if sub.ChartID != nil {
		return s.subs.GetBirth(ctx, *sub.ChartID)
	}
	return s.subs.LatestBirth(ctx, sub.UserID)
}
