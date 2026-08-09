package admin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/store"
)

const adminID = int64(1415937101)

type fakeRepo struct {
	stats     store.Stats
	statsErr  error
	jobs      []store.Job
	ids       []int64
	banned    map[int64]string
	unbanned  []int64
	banErrors error
}

func (f *fakeRepo) Stats(context.Context, time.Time) (store.Stats, error) {
	return f.stats, f.statsErr
}

func (f *fakeRepo) RecentJobs(context.Context, int) ([]store.Job, error) { return f.jobs, nil }

func (f *fakeRepo) AllTelegramIDs(context.Context) ([]int64, error) { return f.ids, nil }

func (f *fakeRepo) BanUser(_ context.Context, tgID int64, reason string) error {
	if f.banErrors != nil {
		return f.banErrors
	}
	if f.banned == nil {
		f.banned = map[int64]string{}
	}
	f.banned[tgID] = reason
	return nil
}

func (f *fakeRepo) UnbanUser(_ context.Context, tgID int64) error {
	f.unbanned = append(f.unbanned, tgID)
	return nil
}

type fakePosts struct {
	preview    string
	previewErr error
	regenned   []string
	regenErr   error
}

func (f *fakePosts) Preview(_ context.Context, kind string, _ time.Time) (string, error) {
	return f.preview + ":" + kind, f.previewErr
}

func (f *fakePosts) Regen(_ context.Context, kind string, day time.Time) error {
	f.regenned = append(f.regenned, kind+":"+day.Format("2006-01-02"))
	return f.regenErr
}

type sent struct{ chatID, text string }

type fakeSender struct {
	messages []sent
	failFor  string
}

func (f *fakeSender) SendHTML(_ context.Context, chatID, text string) (int, error) {
	if f.failFor != "" && chatID == f.failFor {
		return 0, errors.New("заблокировал бота")
	}
	f.messages = append(f.messages, sent{chatID, text})
	return len(f.messages), nil
}

type fakeSubs struct{ n int }

func (f fakeSubs) Count(context.Context, string) (int, error) { return f.n, nil }

func newAdmin(t *testing.T, repo *fakeRepo, posts *fakePosts, sender *fakeSender) *Admin {
	t.Helper()
	a := New(adminID, "@channel", repo, posts, sender, fakeSubs{n: 1200}, 1000, time.UTC)
	a.now = func() time.Time { return time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC) }
	a.pause = 0
	return a
}

// Чужой Telegram ID не должен даже узнать, что админские команды есть.
func TestStrangersGetNothing(t *testing.T) {
	sender := &fakeSender{}
	a := newAdmin(t, &fakeRepo{}, &fakePosts{}, sender)

	if a.Handle(context.Background(), 999, 999, "/stats") {
		t.Fatal("a stranger's command was handled")
	}
	if len(sender.messages) != 0 {
		t.Errorf("stranger received %v", sender.messages)
	}
}

func TestUnknownCommandIsNotSwallowed(t *testing.T) {
	a := newAdmin(t, &fakeRepo{}, &fakePosts{}, &fakeSender{})

	if a.Handle(context.Background(), adminID, adminID, "/birthday") {
		t.Fatal("a regular command must stay with the normal handler")
	}
}

func TestStatsReportsTheNumbers(t *testing.T) {
	repo := &fakeRepo{stats: store.Stats{
		Users: 10, Orders: 4, DeliveredOrders: 3, PendingOrders: 1,
		StarsEarned: 425, ActiveSubs: 2, LLMRequestsToday: 12,
	}}
	sender := &fakeSender{}
	a := newAdmin(t, repo, &fakePosts{}, sender)

	if !a.Handle(context.Background(), adminID, adminID, "/stats") {
		t.Fatal("/stats not handled")
	}
	got := sender.messages[0].text
	for _, want := range []string{"1200", "425", "Активных подписок: <b>2</b>", "12</b>/1000"} {
		if !strings.Contains(got, want) {
			t.Errorf("stats missing %q:\n%s", want, got)
		}
	}
}

func TestHealthShowsFailedJobs(t *testing.T) {
	repo := &fakeRepo{jobs: []store.Job{
		{Key: "daily:2026-08-09", Kind: "daily", Status: "failed", Attempts: 2, LastError: "модель молчит"},
		{Key: "sky:2026-08-09", Kind: "sky", Status: "done", Attempts: 1},
	}}
	sender := &fakeSender{}
	a := newAdmin(t, repo, &fakePosts{}, sender)

	a.Handle(context.Background(), adminID, adminID, "/health")
	got := sender.messages[0].text

	if !strings.Contains(got, "daily:2026-08-09") || !strings.Contains(got, "модель молчит") {
		t.Errorf("health must surface the failure:\n%s", got)
	}
}

func TestPreviewDoesNotTouchTheChannel(t *testing.T) {
	posts := &fakePosts{preview: "текст"}
	sender := &fakeSender{}
	a := newAdmin(t, &fakeRepo{}, posts, sender)

	a.Handle(context.Background(), adminID, adminID, "/preview evening")

	if len(posts.regenned) != 0 {
		t.Error("preview must not publish anything")
	}
	if !strings.Contains(sender.messages[0].text, "текст:evening") {
		t.Errorf("preview reply = %q", sender.messages[0].text)
	}
}

func TestRegenUsesTheGivenDate(t *testing.T) {
	posts := &fakePosts{}
	sender := &fakeSender{}
	a := newAdmin(t, &fakeRepo{}, posts, sender)

	a.Handle(context.Background(), adminID, adminID, "/regen daily 07.08.2026")

	if len(posts.regenned) != 1 || posts.regenned[0] != "daily:2026-08-07" {
		t.Fatalf("regenned = %v, want daily:2026-08-07", posts.regenned)
	}
}

func TestRegenWithoutDateUsesToday(t *testing.T) {
	posts := &fakePosts{}
	a := newAdmin(t, &fakeRepo{}, posts, &fakeSender{})

	a.Handle(context.Background(), adminID, adminID, "/regen sky")

	if len(posts.regenned) != 1 || posts.regenned[0] != "sky:2026-08-09" {
		t.Fatalf("regenned = %v, want sky:2026-08-09", posts.regenned)
	}
}

func TestRegenRejectsUnknownKind(t *testing.T) {
	posts := &fakePosts{}
	sender := &fakeSender{}
	a := newAdmin(t, &fakeRepo{}, posts, sender)

	a.Handle(context.Background(), adminID, adminID, "/regen midnight")

	if len(posts.regenned) != 0 {
		t.Fatal("unknown kind must not be published")
	}
	if !strings.Contains(sender.messages[0].text, "не знаю тип поста") {
		t.Errorf("reply = %q", sender.messages[0].text)
	}
}

func TestBanAndUnban(t *testing.T) {
	repo := &fakeRepo{}
	sender := &fakeSender{}
	a := newAdmin(t, repo, &fakePosts{}, sender)
	ctx := context.Background()

	a.Handle(ctx, adminID, adminID, "/ban 777 спам в личке")
	if repo.banned[777] != "спам в личке" {
		t.Errorf("banned = %v, want the reason kept", repo.banned)
	}

	a.Handle(ctx, adminID, adminID, "/unban 777")
	if len(repo.unbanned) != 1 || repo.unbanned[0] != 777 {
		t.Errorf("unbanned = %v, want [777]", repo.unbanned)
	}

	a.Handle(ctx, adminID, adminID, "/ban не-число")
	if !strings.Contains(sender.messages[len(sender.messages)-1].text, "числом") {
		t.Error("a non-numeric id must be reported")
	}
}

func TestBroadcastReportsDeliveryCounts(t *testing.T) {
	repo := &fakeRepo{ids: []int64{1, 2, 3}}
	sender := &fakeSender{failFor: "2"}
	a := newAdmin(t, repo, &fakePosts{}, sender)

	a.Handle(context.Background(), adminID, adminID, "/broadcast Всем привет")

	last := sender.messages[len(sender.messages)-1].text
	if !strings.Contains(last, "доставлено 2") || !strings.Contains(last, "не доставлено 1") {
		t.Fatalf("report = %q, want 2 delivered and 1 failed", last)
	}
	if sender.messages[0].text != "Всем привет" {
		t.Errorf("broadcast text = %q", sender.messages[0].text)
	}
}

func TestBroadcastWithoutTextExplainsItself(t *testing.T) {
	sender := &fakeSender{}
	a := newAdmin(t, &fakeRepo{ids: []int64{1}}, &fakePosts{}, sender)

	a.Handle(context.Background(), adminID, adminID, "/broadcast")

	if !strings.Contains(sender.messages[0].text, "Нужен текст") {
		t.Errorf("reply = %q", sender.messages[0].text)
	}
	if len(sender.messages) != 1 {
		t.Error("nothing must be sent to users")
	}
}
