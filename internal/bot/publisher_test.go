package bot

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

type fakeSender struct {
	sent        []string
	sentPhotos  []string
	sentButtons [][]LinkButton
	fail        error
	nextID      int
}

func (f *fakeSender) SendHTML(_ context.Context, _ string, text string) (int, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	f.sent = append(f.sent, text)
	f.nextID++
	return f.nextID, nil
}

func (f *fakeSender) SendPhoto(_ context.Context, _, caption, photoURL string) (int, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	f.sentPhotos = append(f.sentPhotos, photoURL)
	f.sent = append(f.sent, caption)
	f.nextID++
	return f.nextID, nil
}

func (f *fakeSender) SendPost(_ context.Context, _, text, photoURL string,
	buttons []LinkButton,
) (int, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	if photoURL != "" {
		f.sentPhotos = append(f.sentPhotos, photoURL)
	}
	f.sent = append(f.sent, text)
	f.sentButtons = append(f.sentButtons, buttons)
	f.nextID++
	return f.nextID, nil
}

type fakeJobs struct {
	claimed map[string]bool
	posts   int
}

func (j *fakeJobs) ClaimJob(_ context.Context, key, _ string, _ time.Time) (bool, error) {
	if j.claimed == nil {
		j.claimed = map[string]bool{}
	}
	if j.claimed[key] {
		return false, nil
	}
	j.claimed[key] = true
	return true, nil
}

func (j *fakeJobs) FinishJob(context.Context, string, error) error { return nil }

func (j *fakeJobs) ResetJob(_ context.Context, key string) error {
	delete(j.claimed, key)
	return nil
}

func (j *fakeJobs) SavePost(context.Context, string, time.Time, int, int64) error {
	j.posts++
	return nil
}

type okCompleter struct{}

func (okCompleter) Complete(context.Context, llm.Request) (llm.Response, error) {
	signs := make([]string, 12)
	for i := range signs {
		signs[i] = `"короткий текст для знака"`
	}
	return llm.Response{
		Content: json.RawMessage(`{"general":"фон дня","color":"индиго","number":7,"signs":[` +
			strings.Join(signs, ",") + `]}`),
		Model: "stub",
	}, nil
}

type deadCompleter struct{}

func (deadCompleter) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{}, errors.New("all models failed")
}

func testEphemerisOrSkip(t *testing.T) *astro.Ephemeris {
	t.Helper()
	path := os.Getenv("SWE_EPHE_PATH")
	if path == "" {
		t.Skip("SWE_EPHE_PATH not set; run tests inside Docker")
	}
	e := astro.NewEphemeris(path)
	t.Cleanup(e.Close)
	return e
}

func newTestPublisher(t *testing.T, c llm.Completer, s PostSender, j Jobs) *Publisher {
	t.Helper()
	ephe := testEphemerisOrSkip(t)
	return NewPublisher(ephe, content.NewGenerator(c), render.NewEmojiRenderer(false), s, j,
		"@test_channel", func(string) {}, nil, "@test_bot")
}

func TestPublishDailySendsOnce(t *testing.T) {
	sender := &fakeSender{}
	jobs := &fakeJobs{}
	p := newTestPublisher(t, okCompleter{}, sender, jobs)
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)

	if err := p.PublishDaily(context.Background(), date); err != nil {
		t.Fatalf("PublishDaily: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.sent))
	}
	if !strings.Contains(sender.sent[0], "фон дня") {
		t.Error("generated text is missing from the post")
	}
	if jobs.posts != 1 {
		t.Errorf("saved %d posts, want 1", jobs.posts)
	}
}

func TestPublishDailyIsIdempotent(t *testing.T) {
	sender := &fakeSender{}
	jobs := &fakeJobs{}
	p := newTestPublisher(t, okCompleter{}, sender, jobs)
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()

	if err := p.PublishDaily(ctx, date); err != nil {
		t.Fatalf("first PublishDaily: %v", err)
	}
	if err := p.PublishDaily(ctx, date); err != nil {
		t.Fatalf("second PublishDaily: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want exactly 1 — a restart must not repost", len(sender.sent))
	}
}

func TestPublishDailyFallsBackWhenLLMIsDead(t *testing.T) {
	sender := &fakeSender{}
	var alerts []string
	ephe := testEphemerisOrSkip(t)
	p := NewPublisher(ephe, content.NewGenerator(deadCompleter{}), render.NewEmojiRenderer(false),
		sender, &fakeJobs{}, "@test_channel", func(msg string) { alerts = append(alerts, msg) }, nil, "@test_bot")

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	if err := p.PublishDaily(context.Background(), date); err != nil {
		t.Fatalf("PublishDaily must not fail when falling back: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1 — the day must not be skipped", len(sender.sent))
	}
	if !strings.Contains(sender.sent[0], "лунный день") {
		t.Error("fallback post must still carry the computed astronomy")
	}
	if len(alerts) == 0 {
		t.Error("an LLM failure must raise an admin alert")
	}
}

type verboseCompleter struct{}

func (verboseCompleter) Complete(context.Context, llm.Request) (llm.Response, error) {
	// Ответ синтаксически верный, но длиннее лимита Telegram. Валидация в
	// content такое бы отклонила, поэтому здесь клиент подменён целиком —
	// проверяем именно защиту на стороне публикатора.
	long := strings.Repeat("я", 700)
	signs := make([]string, 12)
	for i := range signs {
		signs[i] = `"` + long + `"`
	}
	return llm.Response{
		Content: json.RawMessage(`{"general":"фон","color":"с","number":1,"signs":[` +
			strings.Join(signs, ",") + `]}`),
		Model: "stub",
	}, nil
}

func TestPublishDailyFallsBackWhenTextExceedsLimit(t *testing.T) {
	sender := &fakeSender{}
	var alerts []string
	ephe := testEphemerisOrSkip(t)
	p := NewPublisher(ephe, content.NewGenerator(verboseCompleter{}), render.NewEmojiRenderer(false),
		sender, &fakeJobs{}, "@test_channel", func(msg string) { alerts = append(alerts, msg) }, nil, "@test_bot")

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	if err := p.PublishDaily(context.Background(), date); err != nil {
		t.Fatalf("PublishDaily must not fail on an overlong text: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1 — the day must not be skipped", len(sender.sent))
	}
	if n := len([]rune(sender.sent[0])); n > render.TelegramMessageLimit {
		t.Errorf("published %d runes, over the limit", n)
	}
	if len(alerts) == 0 {
		t.Error("an overlong generation must raise an admin alert")
	}
}

func TestPreviewDoesNotPublish(t *testing.T) {
	sender := &fakeSender{}
	jobs := &fakeJobs{claimed: map[string]bool{}}
	p := newTestPublisher(t, okCompleter{}, sender, jobs)

	text, err := p.Preview(context.Background(), "daily", testDay)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if text == "" {
		t.Fatal("preview must return the post text")
	}
	if len(sender.sent) != 0 {
		t.Errorf("preview sent %d messages, want none", len(sender.sent))
	}
	if len(jobs.claimed) != 0 {
		t.Errorf("preview claimed jobs: %v", jobs.claimed)
	}
}

func TestPreviewRejectsUnknownKind(t *testing.T) {
	p := newTestPublisher(t, okCompleter{}, &fakeSender{}, &fakeJobs{claimed: map[string]bool{}})

	if _, err := p.Preview(context.Background(), "нет-такого", testDay); err == nil {
		t.Fatal("unknown kind accepted")
	}
}

// Перевыпуск снимает отметку джобы, иначе повторная публикация молчит.
func TestRegenPublishesAgain(t *testing.T) {
	sender := &fakeSender{}
	jobs := &fakeJobs{claimed: map[string]bool{}}
	p := newTestPublisher(t, okCompleter{}, sender, jobs)
	ctx := context.Background()

	if err := p.PublishDaily(ctx, testDay); err != nil {
		t.Fatalf("PublishDaily: %v", err)
	}
	if err := p.PublishDaily(ctx, testDay); err != nil {
		t.Fatalf("second PublishDaily: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("messages = %d, want 1 — the day is already published", len(sender.sent))
	}

	if err := p.Regen(ctx, "daily", testDay); err != nil {
		t.Fatalf("Regen: %v", err)
	}
	if len(sender.sent) != 2 {
		t.Fatalf("messages = %d after regen, want 2", len(sender.sent))
	}
}

// testDay — сутки, на которые собираются посты в тестах.
var testDay = time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
