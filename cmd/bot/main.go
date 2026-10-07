package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/admin"
	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/bot"
	"github.com/faustyu/astrologya/internal/config"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/external"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/orders"
	"github.com/faustyu/astrologya/internal/render"
	"github.com/faustyu/astrologya/internal/scheduler"
	"github.com/faustyu/astrologya/internal/store"
	"github.com/faustyu/astrologya/internal/tz"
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

	// Провайдер переключается переменной окружения, поэтому в логе видно, чей
	// API отвечает: иначе непонятно, чьи это лимиты и чьи ключи кончились.
	slog.Info("llm provider selected", "provider", cfg.LLMProvider,
		"keys", len(cfg.LLMAPIKeys), "models", cfg.LLMModels)

	guard := llm.NewGuard(
		llm.NewClient(cfg.LLMProvider, cfg.LLMAPIKeys, cfg.LLMModels,
			&http.Client{Timeout: cfg.LLMTimeout}),
		st, cfg.OpenRouterDailyLimit, llm.MinInterval,
	)

	guard.SetNotify(alert)

	// Один рендерер эмодзи на процесс: отказ Telegram гасит premium сразу
	// везде, иначе часть отправок продолжила бы биться о тот же запрет.
	emoji := render.NewEmojiRenderer(cfg.PremiumEmoji)
	sender := bot.NewTelegramSender(tgBot).WithPremium(emoji, alert)

	// Внешние источники sky-поста. Без ключа NASA картинки не будет, но пост
	// выйдет — APOD в пайплайне опционален.
	apod := external.NewAPODClient(cfg.NASAAPIKey, nil)
	var sources bot.SkySources
	if cfg.NASAAPIKey != "" {
		sources = &liveSkySources{
			apod: apod,
			kp:   external.NewKPClient(nil),
		}
	}

	publisher := bot.NewPublisher(
		ephe,
		content.NewGenerator(guard),
		emoji,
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
	subscriber := orders.NewSubscriber(ephe, content.NewGenerator(guard), st, st, sender,
		emoji, alert, astro.Moscow.TZ)
	if err := sch.AddDaily(ctx, "sub_daily", cfg.SubDailyTime, subscriber.SendDaily); err != nil {
		return err
	}
	sch.Start()

	// Поллинг живёт отдельно от расписания: если приём сообщений упадёт,
	// ежедневные посты всё равно выйдут.
	zones := tz.New()
	fsm := bot.NewFSM(external.NewNominatimClient(nominatimUserAgent, nil), zones)

	storeAdapter := &storeAdapter{store: st}
	ui := bot.NewTelegoUI(tgBot).WithPremium(emoji, alert)
	flow := bot.NewOrderFlow(storeAdapter, ui, sender)
	menu := bot.NewMenu(ui, storeAdapter, emoji,
		cfg.TelegramChannel, cfg.TelegramBotUsername, flow.CatalogScreen)
	owner := admin.New(cfg.AdminTelegramID, cfg.TelegramChannel, st, publisher, sender,
		bot.NewMemberCounter(tgBot), cfg.OpenRouterDailyLimit, astro.Moscow.TZ).
		WithScreens(ui, ui, cfg.TelegramBotUsername).
		WithAPOD(apod, sender)

	handler := bot.NewHandler(tgBot, sender, ui, menu, fsm, storeAdapter, flow).WithAdmin(owner)
	if err := handler.SetupCommands(ctx); err != nil {
		slog.Error("setting the command list failed", "err", err)
	}
	go func() {
		if err := handler.Run(ctx); err != nil {
			slog.Error("update polling stopped", "err", err)
			alert("Приём сообщений остановился: " + err.Error())
		}
	}()

	// Очередь разборов: расчёт идёт минутами, поэтому она живёт отдельно от
	// поллинга и от расписания постов.
	worker := orders.NewWorker(ephe, content.NewGenerator(guard), st, sender,
		emoji, alert)
	go worker.Run(ctx, cfg.OrderWorkerInterval)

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

// nominatimUserAgent — обязательный заголовок User-Agent для Nominatim.
const nominatimUserAgent = "astrologya-bot/1.0 (https://github.com/faustyu/astrologya)"

// storeAdapter переводит типы пакета bot в типы хранилища: bot намеренно
// не знает про схему БД.
type storeAdapter struct{ store *store.Store }

func (a *storeAdapter) CreateUser(ctx context.Context, tgID int64, username, firstName string) (int64, error) {
	return a.store.CreateUser(ctx, tgID, username, firstName)
}

func (a *storeAdapter) EnsureUser(ctx context.Context, tgID int64, username, firstName string) (int64, error) {
	return a.store.CreateUser(ctx, tgID, username, firstName)
}

func (a *storeAdapter) LatestCharts(ctx context.Context, userID int64, limit int) ([]int64, error) {
	return a.store.LatestCharts(ctx, userID, limit)
}

func (a *storeAdapter) FreeTransitUsed(ctx context.Context, userID int64) (bool, error) {
	return a.store.FreeTransitUsed(ctx, userID)
}

func (a *storeAdapter) CreateOrder(ctx context.Context, userID int64, code, status string,
	chartID, partnerChartID *int64, payload string,
) (int64, error) {
	return a.store.CreateOrder(ctx, userID, code, status, chartID, partnerChartID, payload)
}

func (a *storeAdapter) MarkOrderPaid(ctx context.Context, orderID int64) error {
	return a.store.MarkOrderPaid(ctx, orderID)
}

func (a *storeAdapter) MarkFreeTransitUsed(ctx context.Context, userID int64) error {
	return a.store.MarkFreeTransitUsed(ctx, userID)
}

func (a *storeAdapter) SavePayment(ctx context.Context, orderID, userID int64, chargeID string, stars int) error {
	return a.store.SavePayment(ctx, store.Payment{
		OrderID: orderID, UserID: userID, ChargeID: chargeID, StarAmount: stars,
	})
}

func (a *storeAdapter) OrderUser(ctx context.Context, orderID int64) (int64, string, error) {
	o, err := a.store.GetOrder(ctx, orderID)
	if err != nil {
		return 0, "", err
	}
	return o.UserID, o.ProductCode, nil
}

func (a *storeAdapter) SaveBirth(ctx context.Context, userID int64, data bot.BirthData) (int64, error) {
	b := store.Birth{
		UserID:      userID,
		BirthDate:   data.Date,
		TimeUnknown: data.TimeUnknown,
		BirthTime:   data.BirthTime,
		PlaceName:   data.Place,
		Lat:         data.Lat,
		Lon:         data.Lon,
		TZ:          data.TZ,
	}
	return a.store.SaveBirth(ctx, userID, b)
}

func (a *storeAdapter) DeleteUser(ctx context.Context, tgID int64) error {
	return a.store.DeleteUser(ctx, tgID)
}

func (a *storeAdapter) IsBanned(ctx context.Context, tgID int64) (bool, error) {
	return a.store.IsBanned(ctx, tgID)
}

func (a *storeAdapter) LinkReferral(ctx context.Context, inviterID, inviteeID int64) error {
	return a.store.LinkReferral(ctx, inviterID, inviteeID)
}

func (a *storeAdapter) RefundPayment(ctx context.Context, chargeID string) (int64, bool, error) {
	r, err := a.store.RefundPayment(ctx, chargeID)
	return r.UserID, r.ByAdmin, err
}

func (a *storeAdapter) RewardReferral(ctx context.Context, inviteeUserID int64) (int64, bool, error) {
	return a.store.RewardReferral(ctx, inviteeUserID)
}

func (a *storeAdapter) UseCredit(ctx context.Context, userID int64, productCode string) (bool, error) {
	return a.store.UseCredit(ctx, userID, productCode)
}

func (a *storeAdapter) Credits(ctx context.Context, userID int64) (map[string]int, error) {
	return a.store.Credits(ctx, userID)
}

// RedeemPromo переводит отказы хранилища в ошибки пакета bot: тексты для
// человека живут рядом с экранами, а не рядом с SQL.
func (a *storeAdapter) RedeemPromo(ctx context.Context, code string, userID int64) (string, error) {
	promo, err := a.store.RedeemPromo(ctx, code, userID)
	switch {
	case err == nil:
		return promo.ProductCode, nil
	case errors.Is(err, store.ErrPromoUsed):
		return "", bot.ErrPromoUsed
	case errors.Is(err, store.ErrPromoExhausted):
		return "", bot.ErrPromoExhausted
	case errors.Is(err, store.ErrPromoDisabled):
		return "", bot.ErrPromoDisabled
	case errors.Is(err, store.ErrPromoUnknown):
		return "", bot.ErrPromoUnknown
	}
	return "", err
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
