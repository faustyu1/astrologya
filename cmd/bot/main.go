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

	publisher := bot.NewPublisher(
		ephe,
		content.NewGenerator(guard),
		render.NewEmojiRenderer(cfg.PremiumEmoji),
		sender,
		st,
		cfg.TelegramChannel,
		alert,
	)

	// Ручной прогон: PUBLISH_NOW=1 публикует пост сразу и завершает процесс.
	if os.Getenv("PUBLISH_NOW") == "1" {
		return publisher.PublishDaily(ctx, time.Now().In(astro.Moscow.TZ))
	}

	sch := scheduler.New(astro.Moscow.TZ)
	if err := sch.AddDaily(ctx, "daily", cfg.PostTimeDaily, publisher.PublishDaily); err != nil {
		return err
	}
	sch.Start()

	// Поллинг живёт отдельно от расписания: если приём сообщений упадёт,
	// ежедневный пост всё равно выйдет.
	handler := bot.NewHandler(tgBot, sender, cfg.TelegramChannel)
	go func() {
		if err := handler.Run(ctx); err != nil {
			slog.Error("update polling stopped", "err", err)
			alert("Приём сообщений остановился: " + err.Error())
		}
	}()

	slog.Info("bot started", "channel", cfg.TelegramChannel, "post_time", cfg.PostTimeDaily)
	alert("Бот запущен. Ежедневный пост в " + cfg.PostTimeDaily + " MSK.")

	<-ctx.Done()
	slog.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sch.Stop(shutdownCtx)
	return nil
}
