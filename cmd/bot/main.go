package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/bot"
	"github.com/faustyu/astrologya/internal/config"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/external"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
	"github.com/faustyu/astrologya/internal/scheduler"
	"github.com/faustyu/astrologya/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Сухой прогон печатает пост в консоль и не трогает ни Telegram, ни базу,
	// поэтому проверяется до загрузки конфига — токен для него не нужен.
	if os.Getenv("PREVIEW") == "1" {
		return preview(ctx)
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	st, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.Migrate(ctx); err != nil {
		return err
	}

	ephe := astro.NewEphemeris(cfg.SwePhePath)
	defer ephe.Close()

	tgBot, err := telego.NewBot(cfg.TelegramBotToken)
	if err != nil {
		return err
	}

	alert := func(msg string) {
		if cfg.AdminTelegramID == 0 {
			return
		}
		_, err := tgBot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: cfg.AdminTelegramID},
			Text:   msg,
		})
		if err != nil {
			slog.Error("admin alert failed", "err", err)
		}
	}

	guard := llm.NewGuard(
		llm.NewClient(cfg.OpenRouterAPIKey, cfg.OpenRouterModels,
			&http.Client{Timeout: cfg.LLMTimeout}),
		st, cfg.OpenRouterDailyLimit, llm.MinInterval,
	)

	sender := bot.NewTelegramSender(tgBot)

	// Внешние источники sky-поста. Без ключа NASA картинки не будет, но пост
	// выйдет — APOD в пайплайне опционален.
	var sources bot.SkySources
	if cfg.NASAAPIKey != "" {
		sources = &liveSkySources{
			apod: external.NewAPODClient(cfg.NASAAPIKey, nil),
			kp:   external.NewKPClient(nil),
		}
	}

	publisher := bot.NewPublisher(
		ephe,
		content.NewGenerator(guard),
		render.NewEmojiRenderer(cfg.PremiumEmoji),
		sender,
		st,
		cfg.TelegramChannel,
		alert,
		sources,
		cfg.TelegramBotUsername,
	)

	// Ручной прогон: PUBLISH_NOW=1 публикует пост сразу и завершает процесс.
	switch os.Getenv("PUBLISH_NOW") {
	case "1", "daily":
		return publisher.PublishDaily(ctx, time.Now().In(astro.Moscow.TZ))
	case "sky":
		return publisher.PublishSky(ctx, time.Now().In(astro.Moscow.TZ))
	case "evening":
		return publisher.PublishEvening(ctx, time.Now().In(astro.Moscow.TZ))
	}

	sch := scheduler.New(astro.Moscow.TZ)
	if err := sch.AddDaily(ctx, "daily", cfg.PostTimeDaily, publisher.PublishDaily); err != nil {
		return err
	}
	if err := sch.AddDaily(ctx, "sky", cfg.PostTimeSky, publisher.PublishSky); err != nil {
		return err
	}
	if err := sch.AddDaily(ctx, "evening", cfg.PostTimeEvening, publisher.PublishEvening); err != nil {
		return err
	}
	sch.Start()

	// Поллинг живёт отдельно от расписания: если приём сообщений упадёт,
	// ежедневные посты всё равно выйдут.
	handler := bot.NewHandler(tgBot, sender, cfg.TelegramChannel)
	go func() {
		if err := handler.Run(ctx); err != nil {
			slog.Error("update polling stopped", "err", err)
			alert("Приём сообщений остановился: " + err.Error())
		}
	}()

	slog.Info("bot started", "channel", cfg.TelegramChannel,
		"daily", cfg.PostTimeDaily, "sky", cfg.PostTimeSky, "evening", cfg.PostTimeEvening)
	alert("Бот запущен. Посты: daily " + cfg.PostTimeDaily + ", sky " +
		cfg.PostTimeSky + ", evening " + cfg.PostTimeEvening + " MSK.")

	<-ctx.Done()
	slog.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sch.Stop(shutdownCtx)
	return nil
}

// liveSkySources — боевая реализация SkySources поверх внешних клиентов.
type liveSkySources struct {
	apod *external.APODClient
	kp   *external.KPClient
}

func (s *liveSkySources) APOD(ctx context.Context, day time.Time) (*external.APOD, error) {
	return s.apod.ForDate(ctx, day)
}

func (s *liveSkySources) Kp(ctx context.Context) (*external.KpReading, error) {
	k, err := s.kp.Latest(ctx)
	if err != nil {
		return nil, err
	}
	return &k, nil
}
