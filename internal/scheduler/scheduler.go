package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Task — единица работы, привязанная к суткам.
type Task func(ctx context.Context, date time.Time) error

type Scheduler struct {
	cron *cron.Cron
	tz   *time.Location
}

func New(tz *time.Location) *Scheduler {
	return &Scheduler{
		cron: cron.New(cron.WithLocation(tz)),
		tz:   tz,
	}
}

// AddDaily принимает время в формате "08:00".
func (s *Scheduler) AddDaily(ctx context.Context, name, hhmm string, task Task) error {
	h, m, err := parseHHMM(hhmm)
	if err != nil {
		return fmt.Errorf("scheduler: %s: %w", name, err)
	}

	spec := fmt.Sprintf("%d %d * * *", m, h)
	_, err = s.cron.AddFunc(spec, func() {
		date := time.Now().In(s.tz).Truncate(24 * time.Hour)
		slog.Info("scheduled task fired", "name", name, "date", date.Format("2006-01-02"))
		if err := task(ctx, date); err != nil {
			slog.Error("scheduled task failed", "name", name, "err", err)
		}
	})
	if err != nil {
		return fmt.Errorf("scheduler: add %s: %w", name, err)
	}
	return nil
}

func (s *Scheduler) Start() { s.cron.Start() }

func (s *Scheduler) Stop(ctx context.Context) {
	stopped := s.cron.Stop()
	select {
	case <-stopped.Done():
	case <-ctx.Done():
	}
}

func parseHHMM(v string) (int, int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(v))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid time %q, want HH:MM: %w", v, err)
	}
	return t.Hour(), t.Minute(), nil
}
