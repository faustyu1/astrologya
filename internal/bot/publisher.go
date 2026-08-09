package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/external"
	"github.com/faustyu/astrologya/internal/render"
)

// SkySources — внешние источники для поста sky. Недоступность источника —
// штатная ситуация: пост уходит без картинки или без Kp.
type SkySources interface {
	APOD(ctx context.Context, day time.Time) (*external.APOD, error)
	Kp(ctx context.Context) (*external.KpReading, error)
}

// Jobs — та часть Store, которая нужна публикатору.
type Jobs interface {
	ClaimJob(ctx context.Context, key, kind string, runAt time.Time) (bool, error)
	FinishJob(ctx context.Context, key string, jobErr error) error
	SavePost(ctx context.Context, kind string, scheduledFor time.Time, messageID int, generationID int64) error
	// ResetJob снимает отметку выполнения, чтобы пост можно было выпустить
	// заново: ключ детерминирован и без сброса повторный выпуск молчит.
	ResetJob(ctx context.Context, key string) error
}

// AlertFunc доставляет сообщение админу в личку.
type AlertFunc func(string)

// orderButtonText — надпись на кнопке под постом канала.
const orderButtonText = "🔮 Мой личный разбор"

type Publisher struct {
	ephe    *astro.Ephemeris
	gen     *content.Generator
	emoji   *render.EmojiRenderer
	posts   PostSender
	jobs    Jobs
	channel string
	alert   AlertFunc
	sources SkySources
	botUser string
}

func NewPublisher(
	ephe *astro.Ephemeris,
	gen *content.Generator,
	emoji *render.EmojiRenderer,
	posts PostSender,
	jobs Jobs,
	channel string,
	alert AlertFunc,
	sources SkySources,
	botUser string,
) *Publisher {
	return &Publisher{ephe: ephe, gen: gen, emoji: emoji, posts: posts,
		jobs: jobs, channel: channel, alert: alert, sources: sources, botUser: botUser}
}

// channelButtons — кнопка на разборы под постом. Дублирует текстовый футер
// намеренно: кнопку удобнее нажать, но при пересылке поста она теряется,
// а строка с ссылкой остаётся.
func (p *Publisher) channelButtons() []LinkButton {
	link := render.BotOrderLink(p.botUser)
	if link == "" {
		return nil
	}
	return []LinkButton{{Text: orderButtonText, URL: link}}
}

// PublishDaily считает небо, генерирует тексты и постит в канал.
// Ключ джобы детерминирован, поэтому перезапуск процесса не даёт второй пост.
func (p *Publisher) PublishDaily(ctx context.Context, date time.Time) error {
	day := date.Truncate(24 * time.Hour)
	return p.claim(ctx, "daily", day, func(ctx context.Context) error {
		return p.publishDaily(ctx, day)
	})
}

// PublishSky публикует пост sky в 14:00. Внешние источники (APOD, Kp)
// опциональны: их сбой не отменяет пост.
func (p *Publisher) PublishSky(ctx context.Context, date time.Time) error {
	day := date.Truncate(24 * time.Hour)
	return p.claim(ctx, "sky", day, func(ctx context.Context) error {
		return p.publishSky(ctx, day)
	})
}

// PublishEvening публикует вечерний пост в 20:00.
func (p *Publisher) PublishEvening(ctx context.Context, date time.Time) error {
	day := date.Truncate(24 * time.Hour)
	return p.claim(ctx, "evening", day, func(ctx context.Context) error {
		return p.publishEvening(ctx, day)
	})
}

// claim берёт джобу по детерминированному ключу и освобождает её по
// завершении. Повторный запуск того же дня просто возвращает nil.
func (p *Publisher) claim(ctx context.Context, kind string, day time.Time, run func(ctx context.Context) error) error {
	key := kind + ":" + day.Format("2006-01-02")

	claimed, err := p.jobs.ClaimJob(ctx, key, kind, day)
	if err != nil {
		return err
	}
	if !claimed {
		slog.Info("post already handled", "key", key)
		return nil
	}

	err = run(ctx)
	if finErr := p.jobs.FinishJob(ctx, key, err); finErr != nil {
		slog.Error("finish job failed", "key", key, "err", finErr)
	}
	return err
}

// buildDaily собирает текст главного поста. Один и тот же путь работает и
// для публикации, и для превью — иначе превью показывало бы не то, что
// выйдет в канал.
func (p *Publisher) buildDaily(ctx context.Context, day time.Time) (string, error) {
	snapshot, err := p.ephe.DailySnapshot(day, astro.Moscow)
	if err != nil {
		p.alert(fmt.Sprintf("Расчёт эфемерид упал на %s: %v", day.Format("02.01.2006"), err))
		return "", fmt.Errorf("bot: snapshot: %w", err)
	}

	// Отказ модели не отменяет пост: астрономия посчитана локально.
	daily, err := p.gen.Daily(ctx, snapshot)
	if err != nil {
		p.alert(fmt.Sprintf("LLM недоступна на %s (%v). Публикую резервный текст.",
			day.Format("02.01.2006"), err))
		slog.Warn("falling back to template content", "err", err)
		daily = content.FallbackContent(snapshot)
	}

	text, err := render.RenderDaily(snapshot, daily, p.emoji, p.botUser)
	if errors.Is(err, render.ErrTooLong) {
		// Модель написала больше, чем влезает в сообщение. Пропускать из-за
		// этого день нельзя, а резервный текст короткий по построению.
		p.alert(fmt.Sprintf("Текст на %s не влез в лимит Telegram (%v). Публикую резервный.",
			day.Format("02.01.2006"), err))
		slog.Warn("generated post too long; falling back to template", "err", err)

		text, err = render.RenderDaily(snapshot, content.FallbackContent(snapshot), p.emoji, p.botUser)
	}
	if err != nil {
		p.alert(fmt.Sprintf("Рендер поста упал на %s: %v", day.Format("02.01.2006"), err))
		return "", fmt.Errorf("bot: render: %w", err)
	}
	return text, nil
}

func (p *Publisher) publishDaily(ctx context.Context, day time.Time) error {
	text, err := p.buildDaily(ctx, day)
	if err != nil {
		return err
	}
	return p.publish(ctx, "daily", day, text, "")
}

// buildSky собирает пост sky тем же путём, что и публикация.
func (p *Publisher) buildSky(ctx context.Context, day time.Time) (render.SkyContent, string, error) {
	snapshot, err := p.ephe.DailySnapshot(day, astro.Moscow)
	if err != nil {
		p.alert(fmt.Sprintf("Расчёт эфемерид упал на %s: %v", day.Format("02.01.2006"), err))
		return render.SkyContent{}, "", fmt.Errorf("bot: snapshot: %w", err)
	}

	// Внешние источники опциональны: их сбой не отменяет пост.
	var apod *external.APOD
	var kp *external.KpReading
	if p.sources != nil {
		if apod, err = p.sources.APOD(ctx, day); err != nil {
			slog.Warn("APOD unavailable", "err", err)
			apod = nil
		}
		if kp, err = p.sources.Kp(ctx); err != nil {
			slog.Warn("Kp index unavailable", "err", err)
			kp = nil
		}
	}

	sky, err := p.gen.Sky(ctx, snapshot, apod, kp)
	if err != nil {
		p.alert(fmt.Sprintf("LLM недоступна на %s (%v). Публикую резервный текст sky.",
			day.Format("02.01.2006"), err))
		slog.Warn("falling back to template sky content", "err", err)
		sky = content.FallbackSky(snapshot, apod, kp)
	}

	caption, err := render.RenderSky(sky, p.emoji, p.botUser)
	if errors.Is(err, render.ErrTooLong) {
		p.alert(fmt.Sprintf("Текст sky на %s не влез в лимит (%v). Публикую резервный.",
			day.Format("02.01.2006"), err))
		slog.Warn("generated sky too long; falling back to template", "err", err)
		sky = content.FallbackSky(snapshot, apod, kp)
		caption, err = render.RenderSky(sky, p.emoji, p.botUser)
	}
	if err != nil {
		p.alert(fmt.Sprintf("Рендер sky упал на %s: %v", day.Format("02.01.2006"), err))
		return render.SkyContent{}, "", fmt.Errorf("bot: render sky: %w", err)
	}
	return sky, caption, nil
}

func (p *Publisher) publishSky(ctx context.Context, day time.Time) error {
	sky, caption, err := p.buildSky(ctx, day)
	if err != nil {
		return err
	}

	var photo string
	if sky.Photo != nil {
		photo = sky.Photo.URL
	}
	return p.publish(ctx, "sky", day, caption, photo)
}

// buildEvening собирает вечерний пост тем же путём, что и публикация.
func (p *Publisher) buildEvening(ctx context.Context, day time.Time) (string, error) {
	snapshot, err := p.ephe.DailySnapshot(day, astro.Moscow)
	if err != nil {
		p.alert(fmt.Sprintf("Расчёт эфемерид упал на %s: %v", day.Format("02.01.2006"), err))
		return "", fmt.Errorf("bot: snapshot: %w", err)
	}

	evening, err := p.gen.Evening(ctx, snapshot)
	if err != nil {
		p.alert(fmt.Sprintf("LLM недоступна на %s (%v). Публикую резервный вечерний текст.",
			day.Format("02.01.2006"), err))
		slog.Warn("falling back to template evening content", "err", err)
		evening = content.FallbackEvening(snapshot)
	}

	text, err := render.RenderEvening(snapshot, evening, p.emoji, p.botUser)
	if errors.Is(err, render.ErrTooLong) {
		p.alert(fmt.Sprintf("Текст evening на %s не влез в лимит (%v). Публикую резервный.",
			day.Format("02.01.2006"), err))
		slog.Warn("generated evening too long; falling back to template", "err", err)
		text, err = render.RenderEvening(snapshot, content.FallbackEvening(snapshot), p.emoji, p.botUser)
	}
	if err != nil {
		p.alert(fmt.Sprintf("Рендер evening упал на %s: %v", day.Format("02.01.2006"), err))
		return "", fmt.Errorf("bot: render evening: %w", err)
	}
	return text, nil
}

func (p *Publisher) publishEvening(ctx context.Context, day time.Time) error {
	text, err := p.buildEvening(ctx, day)
	if err != nil {
		return err
	}
	return p.publish(ctx, "evening", day, text, "")
}

// publish отправляет готовый пост и записывает его. Откат premium-эмодзи
// живёт в отправителе — здесь про них знать не нужно.
func (p *Publisher) publish(ctx context.Context, kind string, day time.Time, text, photoURL string) error {
	messageID, err := p.posts.SendPost(ctx, p.channel, text, photoURL, p.channelButtons())
	if err != nil {
		p.alert(fmt.Sprintf("Не смог опубликовать %s на %s: %v",
			kind, day.Format("02.01.2006"), err))
		return fmt.Errorf("bot: send %s: %w", kind, err)
	}

	if err := p.jobs.SavePost(ctx, kind, day, messageID, 0); err != nil {
		slog.Error("save post failed", "err", err)
	}
	slog.Info("post published", "kind", kind, "date", day.Format("2006-01-02"), "message_id", messageID)
	return nil
}

// PostKinds — типы постов канала. Порядок задаёт вид в подсказках админки.
var PostKinds = []string{"daily", "sky", "evening"}

// Preview собирает пост, но никуда его не отправляет: нужен, чтобы
// посмотреть текст до публикации.
func (p *Publisher) Preview(ctx context.Context, kind string, date time.Time) (string, error) {
	day := date.Truncate(24 * time.Hour)

	switch kind {
	case "daily":
		return p.buildDaily(ctx, day)
	case "sky":
		_, caption, err := p.buildSky(ctx, day)
		return caption, err
	case "evening":
		return p.buildEvening(ctx, day)
	}
	return "", fmt.Errorf("bot: unknown post kind %q", kind)
}

// Regen выпускает пост заново: сбрасывает отметку джобы и публикует.
// Старое сообщение остаётся в канале — удалять его должен человек, чтобы
// случайная перегенерация не стирала то, что уже прочитали.
func (p *Publisher) Regen(ctx context.Context, kind string, date time.Time) error {
	day := date.Truncate(24 * time.Hour)

	if err := p.jobs.ResetJob(ctx, kind+":"+day.Format("2006-01-02")); err != nil {
		return err
	}

	switch kind {
	case "daily":
		return p.PublishDaily(ctx, day)
	case "sky":
		return p.PublishSky(ctx, day)
	case "evening":
		return p.PublishEvening(ctx, day)
	}
	return fmt.Errorf("bot: unknown post kind %q", kind)
}
