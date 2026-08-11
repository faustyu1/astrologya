package orders

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/render"
	"github.com/faustyu/astrologya/internal/store"
)

type fakeCharts struct{ err error }

func (f fakeCharts) NatalChart(_ time.Time, _ astro.Location, timeUnknown bool) (astro.NatalChart, error) {
	if f.err != nil {
		return astro.NatalChart{}, f.err
	}
	return astro.NatalChart{
		Bodies:      []astro.BodyPos{{Body: astro.Sun, Longitude: 25, Sign: astro.Aries, Degree: 25}},
		TimeUnknown: timeUnknown,
	}, nil
}

func (f fakeCharts) TransitsTo(_ astro.NatalChart, _, _ time.Time) ([]astro.Aspect, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []astro.Aspect{{A: astro.Mars, B: astro.Sun, Kind: astro.Square, Orb: 0.5}}, nil
}

type fakeTexts struct {
	err  error
	last content.AnalysisRequest
}

func (f *fakeTexts) Analysis(_ context.Context, r content.AnalysisRequest) (render.Analysis, error) {
	f.last = r
	if f.err != nil {
		return render.Analysis{}, f.err
	}
	return render.Analysis{
		Title:  r.Title,
		Intro:  "Вступление.",
		Blocks: []render.AnalysisBlock{{Head: "Блок", Text: "Текст разбора."}},
		Note:   r.Note,
	}, nil
}

type sentMessage struct{ chatID, text string }
type sentDocument struct {
	chatID, caption, filename string
	size                      int
}

type fakeSender struct {
	messages  []sentMessage
	documents []sentDocument
	err       error
}

func (f *fakeSender) SendHTML(_ context.Context, chatID, text string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.messages = append(f.messages, sentMessage{chatID, text})
	return len(f.messages), nil
}

func (f *fakeSender) SendDocument(_ context.Context, chatID, caption, filename string, data []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.documents = append(f.documents, sentDocument{chatID, caption, filename, len(data)})
	return len(f.documents), nil
}

type fakeRepo struct {
	pending    []store.Order
	births     map[int64]store.Birth
	latest     store.Birth
	latestErr  error
	delivered  []int64
	failed     map[int64]error
	subscribed []struct {
		userID  int64
		chartID *int64
		until   time.Time
	}
}

func (f *fakeRepo) Subscribe(_ context.Context, userID int64, chartID *int64, until time.Time) (int64, error) {
	f.subscribed = append(f.subscribed, struct {
		userID  int64
		chartID *int64
		until   time.Time
	}{userID, chartID, until})
	return int64(len(f.subscribed)), nil
}

func (f *fakeRepo) PendingOrders(context.Context, int) ([]store.Order, error) {
	return f.pending, nil
}

func (f *fakeRepo) GetBirth(_ context.Context, id int64) (store.Birth, error) {
	b, ok := f.births[id]
	if !ok {
		return store.Birth{}, store.ErrNotFound
	}
	return b, nil
}

func (f *fakeRepo) LatestBirth(context.Context, int64) (store.Birth, error) {
	return f.latest, f.latestErr
}

func (f *fakeRepo) MarkOrderDelivered(_ context.Context, id int64) error {
	f.delivered = append(f.delivered, id)
	return nil
}

func (f *fakeRepo) MarkOrderFailed(_ context.Context, id int64, err error) error {
	if f.failed == nil {
		f.failed = map[int64]error{}
	}
	f.failed[id] = err
	return nil
}

func testBirth() store.Birth {
	return store.Birth{
		ID:          7,
		UserID:      1,
		BirthDate:   time.Date(1990, 5, 15, 0, 0, 0, 0, time.UTC),
		TimeUnknown: true,
		PlaceName:   "Москва",
		Lat:         55.7558,
		Lon:         37.6173,
		TZ:          "Europe/Moscow",
	}
}

func testWorker(t *testing.T, repo *fakeRepo, texts *fakeTexts, sender *fakeSender, charts Charts) *Worker {
	t.Helper()
	w := NewWorker(charts, texts, repo, sender, render.NewEmojiRenderer(false), func(string) {})
	w.now = func() time.Time { return time.Date(2026, 8, 9, 10, 0, 0, 0, time.UTC) }
	return w
}

func TestWorkerDeliversFreeTransitWeekAsText(t *testing.T) {
	chartID := int64(7)
	repo := &fakeRepo{
		pending: []store.Order{{ID: 1, UserID: 1, TelegramID: 555,
			ProductCode: TransitWeek, Status: store.OrderPaid, ChartID: &chartID}},
		births: map[int64]store.Birth{7: testBirth()},
	}
	texts := &fakeTexts{}
	sender := &fakeSender{}

	w := testWorker(t, repo, texts, sender, fakeCharts{})
	if err := w.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}

	if len(sender.messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(sender.messages))
	}
	if sender.messages[0].chatID != "555" {
		t.Errorf("chat id = %q, want 555", sender.messages[0].chatID)
	}
	if len(sender.documents) != 0 {
		t.Errorf("transit_week must not ship a PDF, got %d", len(sender.documents))
	}
	if len(repo.delivered) != 1 || repo.delivered[0] != 1 {
		t.Errorf("delivered = %v, want [1]", repo.delivered)
	}
	// Без времени рождения разбор обязан честно это сказать.
	if !strings.Contains(texts.last.Note, "дома") {
		t.Errorf("note = %q, want the time-unknown disclaimer", texts.last.Note)
	}
	if !strings.Contains(texts.last.Facts, "ТРАНЗИТЫ") {
		t.Error("transits must reach the prompt")
	}
}

func TestWorkerShipsPDFForNatal(t *testing.T) {
	chartID := int64(7)
	repo := &fakeRepo{
		pending: []store.Order{{ID: 2, UserID: 1, TelegramID: 555,
			ProductCode: Natal, Status: store.OrderPaid, ChartID: &chartID}},
		births: map[int64]store.Birth{7: testBirth()},
	}
	sender := &fakeSender{}

	w := testWorker(t, repo, &fakeTexts{}, sender, fakeCharts{})
	if err := w.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}

	if len(sender.documents) != 1 {
		t.Fatalf("documents = %d, want 1", len(sender.documents))
	}
	if sender.documents[0].filename != "natal.pdf" {
		t.Errorf("filename = %q, want natal.pdf", sender.documents[0].filename)
	}
	if sender.documents[0].size < 1000 {
		t.Errorf("pdf is %d bytes, suspiciously small", sender.documents[0].size)
	}
	if len(repo.delivered) != 1 {
		t.Errorf("order must be marked delivered, got %v", repo.delivered)
	}
}

// Оплачено — значит доставлено: отказ модели заменяется расчётом.
func TestWorkerFallsBackWhenTheModelFails(t *testing.T) {
	chartID := int64(7)
	repo := &fakeRepo{
		pending: []store.Order{{ID: 3, UserID: 1, TelegramID: 555,
			ProductCode: ForecastMonth, Status: store.OrderPaid, ChartID: &chartID}},
		births: map[int64]store.Birth{7: testBirth()},
	}
	sender := &fakeSender{}

	w := testWorker(t, repo, &fakeTexts{err: errors.New("квота исчерпана")}, sender, fakeCharts{})
	if err := w.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}

	if len(sender.messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(sender.messages))
	}
	if !strings.Contains(sender.messages[0].text, "Расчёт") {
		t.Errorf("fallback must carry the calculation:\n%s", sender.messages[0].text)
	}
	if len(repo.delivered) != 1 {
		t.Errorf("order must still be delivered, got %v", repo.delivered)
	}
	if len(repo.failed) != 0 {
		t.Errorf("order must not be marked failed: %v", repo.failed)
	}
}

func TestWorkerMarksOrderFailedWhenTheChartIsMissing(t *testing.T) {
	repo := &fakeRepo{
		pending: []store.Order{{ID: 4, UserID: 1, TelegramID: 555,
			ProductCode: Natal, Status: store.OrderPaid}},
		latestErr: store.ErrNotFound,
	}
	sender := &fakeSender{}

	w := testWorker(t, repo, &fakeTexts{}, sender, fakeCharts{})
	if err := w.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}

	if _, ok := repo.failed[4]; !ok {
		t.Fatal("order must be marked failed")
	}
	if len(repo.delivered) != 0 {
		t.Error("nothing must be marked delivered")
	}
	// Человек ждёт: молчать нельзя.
	if len(sender.messages) != 1 {
		t.Fatalf("user must be notified, messages = %d", len(sender.messages))
	}
}

func TestWorkerNeedsPartnerChartForSynastry(t *testing.T) {
	chartID := int64(7)
	repo := &fakeRepo{
		pending: []store.Order{{ID: 5, UserID: 1, TelegramID: 555,
			ProductCode: Synastry, Status: store.OrderPaid, ChartID: &chartID}},
		births: map[int64]store.Birth{7: testBirth()},
	}

	w := testWorker(t, repo, &fakeTexts{}, &fakeSender{}, fakeCharts{})
	if err := w.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}
	if _, ok := repo.failed[5]; !ok {
		t.Fatal("synastry without a partner chart must fail loudly")
	}
}

func TestWorkerDeliversSynastryWithBothCharts(t *testing.T) {
	chartID, partnerID := int64(7), int64(8)
	partner := testBirth()
	partner.ID = 8
	partner.PlaceName = "Казань"

	repo := &fakeRepo{
		pending: []store.Order{{ID: 6, UserID: 1, TelegramID: 555,
			ProductCode: Synastry, Status: store.OrderPaid,
			ChartID: &chartID, PartnerChartID: &partnerID}},
		births: map[int64]store.Birth{7: testBirth(), 8: partner},
	}
	texts := &fakeTexts{}
	sender := &fakeSender{}

	w := testWorker(t, repo, texts, sender, fakeCharts{})
	if err := w.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}

	if len(repo.delivered) != 1 {
		t.Fatalf("delivered = %v, want the synastry order", repo.delivered)
	}
	if !strings.Contains(texts.last.Facts, "Казань") {
		t.Error("partner chart must reach the prompt")
	}
	if len(sender.documents) != 1 {
		t.Errorf("synastry ships a PDF, documents = %d", len(sender.documents))
	}
}

// Подписка ничего не считает сразу: она включает утреннюю рассылку.
func TestWorkerActivatesSubscription(t *testing.T) {
	chartID := int64(7)
	repo := &fakeRepo{
		pending: []store.Order{{ID: 9, UserID: 1, TelegramID: 555,
			ProductCode: SubDaily, Status: store.OrderPaid, ChartID: &chartID}},
		births: map[int64]store.Birth{7: testBirth()},
	}
	sender := &fakeSender{}

	w := testWorker(t, repo, &fakeTexts{}, sender, fakeCharts{})
	if err := w.ProcessOnce(context.Background()); err != nil {
		t.Fatalf("ProcessOnce: %v", err)
	}

	if len(repo.subscribed) != 1 {
		t.Fatalf("subscriptions = %d, want 1", len(repo.subscribed))
	}
	got := repo.subscribed[0]
	if got.chartID == nil || *got.chartID != chartID {
		t.Errorf("chart = %v, want %d", got.chartID, chartID)
	}
	if days := got.until.Sub(w.now()).Hours() / 24; days < SubscriptionDays-0.5 || days > SubscriptionDays+0.5 {
		t.Errorf("subscription lasts %.1f days, want %d", days, SubscriptionDays)
	}
	if len(sender.messages) != 1 || !strings.Contains(sender.messages[0].text, "Подписка включена") {
		t.Errorf("messages = %v, want a confirmation", sender.messages)
	}
	if len(repo.delivered) != 1 {
		t.Errorf("order must be marked delivered, got %v", repo.delivered)
	}
	if len(repo.failed) != 0 {
		t.Errorf("subscription must not fail: %v", repo.failed)
	}
}

func TestBirthMomentUsesNoonWhenTimeIsUnknown(t *testing.T) {
	moment, loc, err := BirthMoment(testBirth())
	if err != nil {
		t.Fatalf("BirthMoment: %v", err)
	}
	if loc.TZ.String() != "Europe/Moscow" {
		t.Errorf("location tz = %s, want Europe/Moscow", loc.TZ)
	}
	if got := moment.In(loc.TZ).Format("15:04"); got != "12:00" {
		t.Errorf("local time = %s, want 12:00", got)
	}
}

func TestBirthMomentUsesTheKnownTime(t *testing.T) {
	b := testBirth()
	b.TimeUnknown = false
	at := time.Date(1990, 5, 15, 14, 30, 0, 0, time.UTC)
	b.BirthTime = &at

	moment, loc, err := BirthMoment(b)
	if err != nil {
		t.Fatalf("BirthMoment: %v", err)
	}
	if got := moment.In(loc.TZ).Format("15:04"); got != "14:30" {
		t.Errorf("local time = %s, want 14:30", got)
	}
}

// testFacts — данные рождения в том виде, в каком они уходят в промпт.
func testFacts() content.BirthFacts {
	return content.BirthFacts{
		Date:        time.Date(1990, 5, 15, 12, 0, 0, 0, time.UTC),
		TimeUnknown: true,
		Place:       "Москва",
		TZ:          "Europe/Moscow",
	}
}

// Карты с негодным годом успели попасть в базу до проверки на вводе:
// заказ по такой карте должен объясняться словами, а не диапазоном
// юлианских дней из эфемерид.
func TestBirthMomentRejectsYearOutOfRange(t *testing.T) {
	_, _, err := BirthMoment(store.Birth{
		BirthDate: time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC),
		TZ:        "Europe/Moscow",
	})
	if err == nil {
		t.Fatal("a year-zero chart must not reach the ephemeris")
	}
	if !strings.Contains(err.Error(), "вне поддерживаемого диапазона") {
		t.Errorf("err = %v, want it to name the problem", err)
	}
}

// У каждого товара из каталога должен быть свой сборщик запроса. Забытый
// case в switch не виден при сборке: заказ уходит в очередь, оплачивается и
// падает уже там, с ошибкой «no request builder».
func TestEveryProductHasARequestBuilder(t *testing.T) {
	chartID := int64(7)
	partnerID := int64(8)

	for _, p := range Catalog {
		if p.Code == SubDaily {
			// Подписка не разбор: она включает ежедневную рассылку и идёт
			// другой веткой worker.
			continue
		}
		t.Run(p.Code, func(t *testing.T) {
			order := store.Order{ID: 1, UserID: 1, TelegramID: 555,
				ProductCode: p.Code, Status: store.OrderPaid, ChartID: &chartID}
			if p.RequiresPartner {
				order.PartnerChartID = &partnerID
			}
			repo := &fakeRepo{
				pending: []store.Order{order},
				births:  map[int64]store.Birth{7: testBirth(), 8: testBirth()},
			}
			w := testWorker(t, repo, &fakeTexts{}, &fakeSender{}, fakeCharts{})

			req, err := w.buildRequest(context.Background(), order, p)
			if err != nil {
				t.Fatalf("buildRequest(%s): %v", p.Code, err)
			}
			if req.Task == "" || req.Facts == "" {
				t.Errorf("%s: задание и факты не должны быть пустыми", p.Code)
			}
			if req.Kind != p.Code {
				t.Errorf("%s: kind = %q", p.Code, req.Kind)
			}
		})
	}
}
