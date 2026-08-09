package bot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/external"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

// fakeExternal имитирует внешние источники sky-поста.
type fakeExternal struct {
	apodErr error
	kpErr   error
	apod    *external.APOD
	kp      *external.KpReading
}

func (f *fakeExternal) APOD(context.Context, time.Time) (*external.APOD, error) {
	return f.apod, f.apodErr
}

func (f *fakeExternal) Kp(context.Context) (*external.KpReading, error) {
	return f.kp, f.kpErr
}

// skyEveningCompleter отвечает на запросы и sky, и evening.
type skyEveningCompleter struct{}

func (skyEveningCompleter) Complete(_ context.Context, r llm.Request) (llm.Response, error) {
	if strings.Contains(r.System, "вечерний") {
		return llm.Response{
			Content: json.RawMessage(`{"mood":"Завтра будет спокойный день."}`),
			Model:   "stub",
		}, nil
	}
	return llm.Response{
		Content: json.RawMessage(`{"text":"Сегодня полнолуние, небо яркое."}`),
		Model:   "stub",
	}, nil
}

func newTestPhase2Publisher(t *testing.T, c llm.Completer, s PostSender, src SkySources) *Publisher {
	t.Helper()
	ephe := testEphemerisOrSkip(t)
	return NewPublisher(ephe, content.NewGenerator(c), render.NewEmojiRenderer(false), s, &fakeJobs{},
		"@test_channel", func(string) {}, src, "@test_bot")
}

func TestPublishSkySendsPhotoAndCaption(t *testing.T) {
	sender := &fakeSender{}
	apod := &external.APOD{Title: "Галактика", URL: "https://example.test/a.jpg", MediaType: "image"}
	ext := &fakeExternal{apod: apod, kp: &external.KpReading{Value: 3}}
	p := newTestPhase2Publisher(t, skyEveningCompleter{}, sender, ext)

	if err := p.PublishSky(context.Background(), time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("PublishSky: %v", err)
	}
	if len(sender.sentPhotos) != 1 || sender.sentPhotos[0] != "https://example.test/a.jpg" {
		t.Errorf("sent photos = %v, want the APOD url", sender.sentPhotos)
	}
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0], "Сегодня полнолуние") {
		t.Errorf("sent captions = %v, want sky text", sender.sent)
	}
}

func TestPublishSkySendsPlainWhenNoPhoto(t *testing.T) {
	sender := &fakeSender{}
	p := newTestPhase2Publisher(t, skyEveningCompleter{}, sender, &fakeExternal{})

	if err := p.PublishSky(context.Background(), time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("PublishSky: %v", err)
	}
	if len(sender.sentPhotos) != 0 {
		t.Errorf("sent photos = %v, want none when APOD is missing", sender.sentPhotos)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent texts = %d, want 1", len(sender.sent))
	}
	if strings.Contains(sender.sent[0], "Kp") {
		t.Error("Kp must be absent when data is missing")
	}
}

func TestPublishSkyFallsBackWhenLLMIsDead(t *testing.T) {
	sender := &fakeSender{}
	var alerts []string
	ephe := testEphemerisOrSkip(t)
	p := NewPublisher(ephe, content.NewGenerator(deadCompleter{}), render.NewEmojiRenderer(false),
		sender, &fakeJobs{}, "@test_channel", func(s string) { alerts = append(alerts, s) },
		&fakeExternal{apod: &external.APOD{Title: "Галактика", URL: "https://x/a.jpg", MediaType: "image"}},
		"@test_bot")

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	if err := p.PublishSky(context.Background(), date); err != nil {
		t.Fatalf("PublishSky must not fail when LLM is dead: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1 — the day must not be skipped", len(sender.sent))
	}
	if len(alerts) == 0 {
		t.Error("an LLM failure must raise an admin alert")
	}
}

func TestPublishSkyIsIdempotent(t *testing.T) {
	sender := &fakeSender{}
	p := newTestPhase2Publisher(t, skyEveningCompleter{}, sender, &fakeExternal{})

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()
	if err := p.PublishSky(ctx, date); err != nil {
		t.Fatalf("first PublishSky: %v", err)
	}
	if err := p.PublishSky(ctx, date); err != nil {
		t.Fatalf("second PublishSky: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want exactly 1 — restart must not repost", len(sender.sent))
	}
}

func TestPublishEveningSendsOnce(t *testing.T) {
	sender := &fakeSender{}
	p := newTestPhase2Publisher(t, skyEveningCompleter{}, sender, &fakeExternal{})

	if err := p.PublishEvening(context.Background(), time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("PublishEvening: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.sent))
	}
	for _, want := range []string{"Карта дня", render.BotOrderLink("@test_bot")} {
		if !strings.Contains(sender.sent[0], want) {
			t.Errorf("output is missing %q", want)
		}
	}
}

// Каждый пост канала уходит с кнопкой на бота: текст переживает пересылку,
// кнопка удобнее в нажатии, поэтому нужны обе.
func TestEveryPostCarriesTheOrderButton(t *testing.T) {
	ctx := context.Background()
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)

	for name, publish := range map[string]func(*Publisher) error{
		"daily":   func(p *Publisher) error { return p.PublishDaily(ctx, date) },
		"sky":     func(p *Publisher) error { return p.PublishSky(ctx, date) },
		"evening": func(p *Publisher) error { return p.PublishEvening(ctx, date) },
	} {
		sender := &fakeSender{}
		p := newTestPhase2Publisher(t, skyEveningCompleter{}, sender, &fakeExternal{})

		if err := publish(p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(sender.sentButtons) != 1 || len(sender.sentButtons[0]) != 1 {
			t.Fatalf("%s: buttons = %#v, want exactly one", name, sender.sentButtons)
		}
		if got := sender.sentButtons[0][0].URL; got != render.BotOrderLink("@test_bot") {
			t.Errorf("%s: button URL = %q", name, got)
		}
	}
}

// Без юзернейма бота рекламировать нечего: кнопка не должна появляться
// пустой ссылкой.
func TestPostsSkipTheButtonWithoutABotUsername(t *testing.T) {
	sender := &fakeSender{}
	ephe := testEphemerisOrSkip(t)
	p := NewPublisher(ephe, content.NewGenerator(skyEveningCompleter{}),
		render.NewEmojiRenderer(false), sender, &fakeJobs{},
		"@test_channel", func(string) {}, &fakeExternal{}, "")

	if err := p.PublishEvening(context.Background(),
		time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("PublishEvening: %v", err)
	}
	if len(sender.sentButtons) != 1 || sender.sentButtons[0] != nil {
		t.Errorf("buttons = %#v, want none", sender.sentButtons)
	}
}

func TestPublishEveningIsIdempotent(t *testing.T) {
	sender := &fakeSender{}
	p := newTestPhase2Publisher(t, skyEveningCompleter{}, sender, &fakeExternal{})

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()
	if err := p.PublishEvening(ctx, date); err != nil {
		t.Fatalf("first PublishEvening: %v", err)
	}
	if err := p.PublishEvening(ctx, date); err != nil {
		t.Fatalf("second PublishEvening: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Errorf("sent %d messages, want exactly 1", len(sender.sent))
	}
}

func TestPublishEveningFallsBackWhenLLMIsDead(t *testing.T) {
	sender := &fakeSender{}
	p := NewPublisher(testEphemerisOrSkip(t), content.NewGenerator(deadCompleter{}), render.NewEmojiRenderer(false),
		sender, &fakeJobs{}, "@test_channel", func(string) {}, &fakeExternal{}, "@test_bot")

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	if err := p.PublishEvening(context.Background(), date); err != nil {
		t.Fatalf("PublishEvening must not fail when LLM is dead: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.sent))
	}
	if !strings.Contains(sender.sent[0], "Карта дня") {
		t.Error("fallback must still carry the card")
	}
}
