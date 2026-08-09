package orders

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/render"
	"github.com/faustyu/astrologya/internal/store"
)

type fakeSubs struct {
	active    []store.Subscription
	births    map[int64]store.Birth
	latest    store.Birth
	latestErr error
	expired   int
}

func (f *fakeSubs) ActiveSubscriptions(context.Context, time.Time) ([]store.Subscription, error) {
	return f.active, nil
}

func (f *fakeSubs) DeactivateExpired(context.Context, time.Time) (int, error) {
	f.expired++
	return 0, nil
}

func (f *fakeSubs) GetBirth(_ context.Context, id int64) (store.Birth, error) {
	b, ok := f.births[id]
	if !ok {
		return store.Birth{}, store.ErrNotFound
	}
	return b, nil
}

func (f *fakeSubs) LatestBirth(context.Context, int64) (store.Birth, error) {
	return f.latest, f.latestErr
}

type fakeJobGuard struct {
	claimed  map[string]bool
	finished map[string]error
}

func (j *fakeJobGuard) ClaimJob(_ context.Context, key, _ string, _ time.Time) (bool, error) {
	if j.claimed == nil {
		j.claimed = map[string]bool{}
	}
	if j.claimed[key] {
		return false, nil
	}
	j.claimed[key] = true
	return true, nil
}

func (j *fakeJobGuard) FinishJob(_ context.Context, key string, err error) error {
	if j.finished == nil {
		j.finished = map[string]error{}
	}
	j.finished[key] = err
	return nil
}

func testSubscriber(subs *fakeSubs, jobs *fakeJobGuard, texts Texts, sender Sender, charts Charts) *Subscriber {
	return NewSubscriber(charts, texts, subs, jobs, sender,
		render.NewEmojiRenderer(false), func(string) {}, astro.Moscow.TZ)
}

func subscriptionDay() time.Time {
	return time.Date(2026, 8, 9, 0, 0, 0, 0, time.UTC)
}

func TestSubscriberMailsEveryActiveSubscription(t *testing.T) {
	chartID := int64(7)
	subs := &fakeSubs{
		active: []store.Subscription{
			{ID: 1, UserID: 1, TelegramID: 111, ChartID: &chartID},
			{ID: 2, UserID: 2, TelegramID: 222, ChartID: &chartID},
		},
		births: map[int64]store.Birth{7: testBirth()},
	}
	sender := &fakeSender{}
	jobs := &fakeJobGuard{}

	s := testSubscriber(subs, jobs, &fakeTexts{}, sender, fakeCharts{})
	if err := s.SendDaily(context.Background(), subscriptionDay()); err != nil {
		t.Fatalf("SendDaily: %v", err)
	}

	if len(sender.messages) != 2 {
		t.Fatalf("messages = %d, want 2", len(sender.messages))
	}
	if sender.messages[0].chatID != "111" || sender.messages[1].chatID != "222" {
		t.Errorf("recipients = %q/%q", sender.messages[0].chatID, sender.messages[1].chatID)
	}
	if subs.expired != 1 {
		t.Error("expired subscriptions must be swept before the mailing")
	}
}

// Ключ джобы детерминирован: повторный запуск в те же сутки молчит.
func TestSubscriberDoesNotMailTwiceForTheSameDay(t *testing.T) {
	chartID := int64(7)
	subs := &fakeSubs{
		active: []store.Subscription{{ID: 1, UserID: 1, TelegramID: 111, ChartID: &chartID}},
		births: map[int64]store.Birth{7: testBirth()},
	}
	sender := &fakeSender{}
	jobs := &fakeJobGuard{}
	ctx := context.Background()

	s := testSubscriber(subs, jobs, &fakeTexts{}, sender, fakeCharts{})
	if err := s.SendDaily(ctx, subscriptionDay()); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	if err := s.SendDaily(ctx, subscriptionDay()); err != nil {
		t.Fatalf("second pass: %v", err)
	}

	if len(sender.messages) != 1 {
		t.Fatalf("messages = %d, want 1 after two passes", len(sender.messages))
	}
	if _, ok := jobs.claimed["sub_daily:2026-08-09"]; !ok {
		t.Error("the job key must carry the date")
	}
}

// Один сломанный подписчик не должен обрывать рассылку остальным.
func TestSubscriberKeepsGoingAfterOneFailure(t *testing.T) {
	good := int64(7)
	missing := int64(99)
	subs := &fakeSubs{
		active: []store.Subscription{
			{ID: 1, UserID: 1, TelegramID: 111, ChartID: &missing},
			{ID: 2, UserID: 2, TelegramID: 222, ChartID: &good},
		},
		births: map[int64]store.Birth{7: testBirth()},
	}
	sender := &fakeSender{}
	jobs := &fakeJobGuard{}

	s := testSubscriber(subs, jobs, &fakeTexts{}, sender, fakeCharts{})
	err := s.SendDaily(context.Background(), subscriptionDay())
	if err == nil {
		t.Fatal("the failure must be reported")
	}
	if len(sender.messages) != 1 || sender.messages[0].chatID != "222" {
		t.Fatalf("messages = %#v, want the healthy subscriber served", sender.messages)
	}
	if jobs.finished["sub_daily:2026-08-09"] == nil {
		t.Error("the job must record the failure")
	}
}

// Отказ модели не отменяет утреннее письмо: числа посчитаны локально.
func TestSubscriberFallsBackWhenTheModelFails(t *testing.T) {
	chartID := int64(7)
	subs := &fakeSubs{
		active: []store.Subscription{{ID: 1, UserID: 1, TelegramID: 111, ChartID: &chartID}},
		births: map[int64]store.Birth{7: testBirth()},
	}
	sender := &fakeSender{}

	s := testSubscriber(subs, &fakeJobGuard{}, &fakeTexts{err: errors.New("лимит")}, sender, fakeCharts{})
	if err := s.SendDaily(context.Background(), subscriptionDay()); err != nil {
		t.Fatalf("SendDaily: %v", err)
	}

	if len(sender.messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(sender.messages))
	}
	if !strings.Contains(sender.messages[0].text, "Расчёт") {
		t.Errorf("fallback must carry the calculation:\n%s", sender.messages[0].text)
	}
}

func TestDailyPersonalRequestNamesTheDay(t *testing.T) {
	req := DailyPersonalRequest(testFacts(), astro.NatalChart{TimeUnknown: true},
		nil, subscriptionDay(), astro.Moscow.TZ)

	if req.Kind != SubDaily {
		t.Errorf("kind = %q, want %q", req.Kind, SubDaily)
	}
	if !strings.Contains(req.Title, "09.08.2026") {
		t.Errorf("title = %q, want the date", req.Title)
	}
	if !strings.Contains(req.Task, "09.08.2026") {
		t.Errorf("task = %q, want the date", req.Task)
	}
}
