package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/render"
)

type Sender interface {
	SendHTML(ctx context.Context, chatID, text string) (int, error)
}

// Jobs — та часть Store, которая нужна публикатору.
type Jobs interface {
	ClaimJob(ctx context.Context, key, kind string, runAt time.Time) (bool, error)
	FinishJob(ctx context.Context, key string, jobErr error) error
	SavePost(ctx context.Context, kind string, scheduledFor time.Time, messageID int, generationID int64) error
}

// AlertFunc доставляет сообщение админу в личку.
type AlertFunc func(string)

type Publisher struct {
	ephe    *astro.Ephemeris
	gen     *content.Generator
	emoji   *render.EmojiRenderer
	sender  Sender
	jobs    Jobs
	channel string
	alert   AlertFunc
}

func NewPublisher(
	ephe *astro.Ephemeris,
	gen *content.Generator,
	emoji *render.EmojiRenderer,
	sender Sender,
	jobs Jobs,
	channel string,
	alert AlertFunc,
) *Publisher {
	return &Publisher{ephe: ephe, gen: gen, emoji: emoji, sender: sender,
		jobs: jobs, channel: channel, alert: alert}
}

// PublishDaily считает небо, генерирует тексты и постит в канал.
// Ключ джобы детерминирован, поэтому перезапуск процесса не даёт второй пост.
func (p *Publisher) PublishDaily(ctx context.Context, date time.Time) error {
	day := date.Truncate(24 * time.Hour)
	key := "daily:" + day.Format("2006-01-02")

	claimed, err := p.jobs.ClaimJob(ctx, key, "daily", day)
	if err != nil {
		return err
	}
	if !claimed {
		slog.Info("daily post already handled", "key", key)
		return nil
	}

	err = p.publishDaily(ctx, day)
	if finErr := p.jobs.FinishJob(ctx, key, err); finErr != nil {
		slog.Error("finish job failed", "key", key, "err", finErr)
	}
	return err
}

func (p *Publisher) publishDaily(ctx context.Context, day time.Time) error {
	snapshot, err := p.ephe.DailySnapshot(day, astro.Moscow)
	if err != nil {
		p.alert(fmt.Sprintf("Расчёт эфемерид упал на %s: %v", day.Format("02.01.2006"), err))
		return fmt.Errorf("bot: snapshot: %w", err)
	}

	// Отказ модели не отменяет пост: астрономия посчитана локально.
	daily, err := p.gen.Daily(ctx, snapshot)
	if err != nil {
		p.alert(fmt.Sprintf("LLM недоступна на %s (%v). Публикую резервный текст.",
			day.Format("02.01.2006"), err))
		slog.Warn("falling back to template content", "err", err)
		daily = content.FallbackContent(snapshot)
	}

	text, err := render.RenderDaily(snapshot, daily, p.emoji)
	if errors.Is(err, render.ErrTooLong) {
		// Модель написала больше, чем влезает в сообщение. Пропускать из-за
		// этого день нельзя, а резервный текст короткий по построению.
		p.alert(fmt.Sprintf("Текст на %s не влез в лимит Telegram (%v). Публикую резервный.",
			day.Format("02.01.2006"), err))
		slog.Warn("generated post too long; falling back to template", "err", err)

		daily = content.FallbackContent(snapshot)
		text, err = render.RenderDaily(snapshot, daily, p.emoji)
	}
	if err != nil {
		p.alert(fmt.Sprintf("Рендер поста упал на %s: %v", day.Format("02.01.2006"), err))
		return fmt.Errorf("bot: render: %w", err)
	}

	messageID, err := p.sender.SendHTML(ctx, p.channel, text)
	if err != nil {
		// Custom emoji запрещены ботам без юзернейма с Fragment.
		// Отключаем их навсегда и пробуем ещё раз обычными символами.
		if p.emoji.Enabled() {
			slog.Warn("send failed with premium emoji; disabling them", "err", err)
			p.emoji.Disable()
			p.alert("Premium-эмодзи отклонены Telegram, переключился на обычные.")

			if text, err = render.RenderDaily(snapshot, daily, p.emoji); err != nil {
				return fmt.Errorf("bot: re-render: %w", err)
			}
			messageID, err = p.sender.SendHTML(ctx, p.channel, text)
		}
		if err != nil {
			p.alert(fmt.Sprintf("Не смог опубликовать пост на %s: %v",
				day.Format("02.01.2006"), err))
			return fmt.Errorf("bot: send: %w", err)
		}
	}

	if err := p.jobs.SavePost(ctx, "daily", day, messageID, 0); err != nil {
		slog.Error("save post failed", "err", err)
	}
	slog.Info("daily post published", "date", day.Format("2006-01-02"), "message_id", messageID)
	return nil
}

// TelegramSender — боевая реализация Sender поверх telego.
type TelegramSender struct{ bot *telego.Bot }

func NewTelegramSender(b *telego.Bot) *TelegramSender { return &TelegramSender{bot: b} }

// ResolveChatID различает канал по юзернейму и личный чат по числовому id.
func ResolveChatID(v string) (telego.ChatID, error) {
	if strings.HasPrefix(v, "@") {
		return telego.ChatID{Username: v}, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return telego.ChatID{}, fmt.Errorf("bot: chat id %q is neither @username nor a number", v)
	}
	return telego.ChatID{ID: id}, nil
}

func (s *TelegramSender) SendHTML(ctx context.Context, chatID, text string) (int, error) {
	target, err := ResolveChatID(chatID)
	if err != nil {
		return 0, err
	}

	msg, err := s.bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:             target,
		Text:               text,
		ParseMode:          telego.ModeHTML,
		LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
	})
	if err != nil {
		return 0, err
	}
	return msg.MessageID, nil
}
