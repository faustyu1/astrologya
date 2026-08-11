package orders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/render"
	"github.com/faustyu/astrologya/internal/store"
	"github.com/faustyu/astrologya/internal/tz"
)

// Charts — расчётная часть. Реализуется *astro.Ephemeris.
type Charts interface {
	NatalChart(birth time.Time, loc astro.Location, timeUnknown bool) (astro.NatalChart, error)
	TransitsTo(n astro.NatalChart, from, to time.Time) ([]astro.Aspect, error)
}

// Texts — генерация разбора. Реализуется *content.Generator.
type Texts interface {
	Analysis(ctx context.Context, r content.AnalysisRequest) (render.Analysis, error)
}

// Repo — та часть хранилища, которая нужна очереди.
type Repo interface {
	PendingOrders(ctx context.Context, limit int) ([]store.Order, error)
	GetBirth(ctx context.Context, id int64) (store.Birth, error)
	LatestBirth(ctx context.Context, userID int64) (store.Birth, error)
	MarkOrderDelivered(ctx context.Context, id int64) error
	MarkOrderFailed(ctx context.Context, id int64, orderErr error) error
	// Subscribe включает подписку до указанного срока или продлевает её.
	Subscribe(ctx context.Context, userID int64, chartID *int64, until time.Time) (int64, error)
}

// Sender доставляет разбор в личку.
type Sender interface {
	SendHTML(ctx context.Context, chatID, text string) (int, error)
	SendDocument(ctx context.Context, chatID, caption, filename string, data []byte) (int, error)
}

// AlertFunc уводит проблему админу в ЛС.
type AlertFunc func(string)

// batchSize — сколько заказов берём за один проход. Разбор идёт минуты,
// поэтому очередь намеренно узкая: лучше медленно, чем упереться в лимит
// модели и завалить всю пачку сразу.
const batchSize = 5

// Окна транзитов для товаров.
const (
	transitWeekWindow  = 7 * 24 * time.Hour
	forecastMonthDays  = 30 * 24 * time.Hour
	questionLookWindow = 30 * 24 * time.Hour
	goodDaysWindow     = 30 * 24 * time.Hour
	forecastYearDays   = 365 * 24 * time.Hour
)

type Worker struct {
	charts Charts
	texts  Texts
	repo   Repo
	sender Sender
	emoji  *render.EmojiRenderer
	alert  AlertFunc
	tz     *time.Location
	now    func() time.Time
}

func NewWorker(charts Charts, texts Texts, repo Repo, sender Sender,
	emoji *render.EmojiRenderer, alert AlertFunc,
) *Worker {
	return &Worker{
		charts: charts, texts: texts, repo: repo, sender: sender,
		emoji: emoji, alert: alert, tz: astro.Moscow.TZ, now: time.Now,
	}
}

// Run крутит очередь до отмены контекста.
func (w *Worker) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.ProcessOnce(ctx); err != nil {
				slog.Error("order queue pass failed", "err", err)
			}
		}
	}
}

// ProcessOnce обрабатывает одну пачку заказов.
func (w *Worker) ProcessOnce(ctx context.Context) error {
	pending, err := w.repo.PendingOrders(ctx, batchSize)
	if err != nil {
		return err
	}

	for _, o := range pending {
		if err := w.deliver(ctx, o); err != nil {
			slog.Error("order failed", "order_id", o.ID, "product", o.ProductCode, "err", err)
			w.alert(fmt.Sprintf("Заказ #%d (%s) не исполнен: %v", o.ID, o.ProductCode, err))

			if markErr := w.repo.MarkOrderFailed(ctx, o.ID, err); markErr != nil {
				slog.Error("mark order failed", "order_id", o.ID, "err", markErr)
			}
			// Человек заплатил и ждёт: молчать нельзя.
			w.notifyFailure(ctx, o)
			continue
		}
		slog.Info("order delivered", "order_id", o.ID, "product", o.ProductCode)
	}
	return nil
}

func (w *Worker) deliver(ctx context.Context, o store.Order) error {
	product, ok := ByCode(o.ProductCode)
	if !ok {
		return fmt.Errorf("orders: unknown product %q", o.ProductCode)
	}

	// Подписка ничего не считает прямо сейчас: она включает утреннюю
	// рассылку, которая живёт по расписанию.
	if product.Code == SubDaily {
		return w.activateSubscription(ctx, o)
	}

	req, err := w.buildRequest(ctx, o, product)
	if err != nil {
		return err
	}

	// Отказ модели не отменяет доставку: числа посчитаны локально.
	analysis, err := w.texts.Analysis(ctx, req)
	if err != nil {
		slog.Warn("analysis generation failed; delivering the raw calculation",
			"order_id", o.ID, "err", err)
		w.alert(fmt.Sprintf("LLM недоступна для заказа #%d (%v). Отдаю расчёт без текста.", o.ID, err))
		analysis = content.FallbackAnalysis(req)
	}

	parts, err := render.RenderAnalysis(analysis, w.emoji)
	if err != nil {
		return fmt.Errorf("orders: render: %w", err)
	}

	chatID := fmt.Sprintf("%d", o.TelegramID)
	for _, part := range parts {
		if _, err := w.sender.SendHTML(ctx, chatID, part); err != nil {
			return fmt.Errorf("orders: send: %w", err)
		}
	}

	if product.DeliversPDF {
		// PDF — приятное дополнение, но не повод потерять уже отправленный
		// разбор: об ошибке узнаёт админ, заказ считается доставленным.
		if data, err := render.RenderPDF(analysis); err != nil {
			slog.Error("pdf render failed", "order_id", o.ID, "err", err)
			w.alert(fmt.Sprintf("PDF для заказа #%d не собрался: %v", o.ID, err))
		} else if _, err := w.sender.SendDocument(ctx, chatID, analysis.Title,
			pdfFileName(product.Code), data); err != nil {
			slog.Error("pdf send failed", "order_id", o.ID, "err", err)
			w.alert(fmt.Sprintf("PDF для заказа #%d не ушёл: %v", o.ID, err))
		}
	}

	return w.repo.MarkOrderDelivered(ctx, o.ID)
}

// activateSubscription включает утреннюю рассылку на срок из каталога.
func (w *Worker) activateSubscription(ctx context.Context, o store.Order) error {
	chartID := o.ChartID
	if chartID == nil {
		birth, err := w.repo.LatestBirth(ctx, o.UserID)
		if err != nil {
			return err
		}
		chartID = &birth.ID
	}

	until := w.now().Add(SubscriptionDays * 24 * time.Hour)
	if _, err := w.repo.Subscribe(ctx, o.UserID, chartID, until); err != nil {
		return err
	}

	text := fmt.Sprintf(
		"Подписка включена. Каждое утро в 09:00 буду присылать личный прогноз "+
			"по твоей карте — до %s.", until.In(w.tz).Format("02.01.2006"))
	if _, err := w.sender.SendHTML(ctx, fmt.Sprintf("%d", o.TelegramID), text); err != nil {
		return fmt.Errorf("orders: send: %w", err)
	}
	return w.repo.MarkOrderDelivered(ctx, o.ID)
}

// buildRequest собирает факты и задание для модели под конкретный товар.
func (w *Worker) buildRequest(ctx context.Context, o store.Order, p Product) (content.AnalysisRequest, error) {
	birth, err := w.birthFor(ctx, o.UserID, o.ChartID)
	if err != nil {
		return content.AnalysisRequest{}, err
	}
	natal, facts, err := w.chartOf(birth)
	if err != nil {
		return content.AnalysisRequest{}, err
	}

	now := w.now()

	switch p.Code {
	case Natal:
		return NatalRequest(facts, natal), nil

	case TransitWeek, ForecastMonth, Question, GoodDays, ForecastYear:
		window := map[string]time.Duration{
			TransitWeek:   transitWeekWindow,
			ForecastMonth: forecastMonthDays,
			Question:      questionLookWindow,
			GoodDays:      goodDaysWindow,
			ForecastYear:  forecastYearDays,
		}[p.Code]

		transits, err := w.charts.TransitsTo(natal, now, now.Add(window))
		if err != nil {
			return content.AnalysisRequest{}, fmt.Errorf("orders: transits: %w", err)
		}
		switch p.Code {
		case TransitWeek:
			return TransitWeekRequest(facts, natal, transits, now, now.Add(window), w.tz), nil
		case ForecastMonth:
			return ForecastMonthRequest(facts, natal, transits, now, now.Add(window), w.tz), nil
		case GoodDays:
			return GoodDaysRequest(facts, natal, transits, now, now.Add(window), w.tz), nil
		case ForecastYear:
			return ForecastYearRequest(facts, natal, transits, now, now.Add(window), w.tz), nil
		default:
			return QuestionRequest(facts, natal, transits, o.Payload, w.tz), nil
		}

	case Synastry:
		if o.PartnerChartID == nil {
			return content.AnalysisRequest{}, errors.New("orders: synastry needs a partner chart")
		}
		partner, err := w.repo.GetBirth(ctx, *o.PartnerChartID)
		if err != nil {
			return content.AnalysisRequest{}, fmt.Errorf("orders: partner chart: %w", err)
		}
		partnerNatal, partnerFacts, err := w.chartOf(partner)
		if err != nil {
			return content.AnalysisRequest{}, err
		}
		aspects := astro.Synastry(natal, partnerNatal)
		return SynastryRequest(facts, partnerFacts, natal, partnerNatal, aspects), nil
	}

	return content.AnalysisRequest{}, fmt.Errorf("orders: no request builder for %q", p.Code)
}

func (w *Worker) birthFor(ctx context.Context, userID int64, chartID *int64) (store.Birth, error) {
	if chartID != nil {
		return w.repo.GetBirth(ctx, *chartID)
	}
	return w.repo.LatestBirth(ctx, userID)
}

// chartOf считает натальную карту по сохранённым данным рождения.
func (w *Worker) chartOf(b store.Birth) (astro.NatalChart, content.BirthFacts, error) {
	moment, loc, err := BirthMoment(b)
	if err != nil {
		return astro.NatalChart{}, content.BirthFacts{}, err
	}

	natal, err := w.charts.NatalChart(moment, loc, b.TimeUnknown)
	if err != nil {
		return astro.NatalChart{}, content.BirthFacts{}, fmt.Errorf("orders: natal chart: %w", err)
	}

	facts := content.BirthFacts{
		Date:        moment.In(loc.TZ),
		TimeUnknown: b.TimeUnknown,
		Place:       b.PlaceName,
		TZ:          b.TZ,
	}
	return natal, facts, nil
}

// BirthMoment переводит сохранённые дату, время и место в момент UTC.
// Неизвестное время — полдень по местному: так ошибка положения Луны
// минимальна, а дома всё равно не считаются.
func BirthMoment(b store.Birth) (time.Time, astro.Location, error) {
	loc, err := tz.Load(b.TZ)
	if err != nil {
		return time.Time{}, astro.Location{}, err
	}
	// Карты с негодным годом попадали в базу до проверки на вводе. Такую
	// лучше назвать своим именем здесь, чем разбирать потом сообщение
	// эфемерид про диапазон юлианских дней.
	if b.BirthDate.Year() < astro.MinChartYear {
		return time.Time{}, astro.Location{}, fmt.Errorf(
			"orders: год рождения %d вне поддерживаемого диапазона (с %d)",
			b.BirthDate.Year(), astro.MinChartYear)
	}

	hour, minute := 12, 0
	if !b.TimeUnknown && b.BirthTime != nil {
		hour, minute = b.BirthTime.Hour(), b.BirthTime.Minute()
	}

	local := time.Date(b.BirthDate.Year(), b.BirthDate.Month(), b.BirthDate.Day(),
		hour, minute, 0, 0, loc)

	return local.UTC(), astro.Location{Lat: b.Lat, Lon: b.Lon, TZ: loc}, nil
}

// notifyFailure сообщает человеку, что заказ не исполнен.
func (w *Worker) notifyFailure(ctx context.Context, o store.Order) {
	text := "Не смог собрать разбор — я уже разбираюсь, что пошло не так. " +
		"Напиши, если не получишь его в ближайшее время."
	if _, err := w.sender.SendHTML(ctx, fmt.Sprintf("%d", o.TelegramID), text); err != nil {
		slog.Error("failure notice not delivered", "order_id", o.ID, "err", err)
	}
}

func pdfFileName(code string) string { return code + ".pdf" }
