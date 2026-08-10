package bot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/external"
)

type fakeGeocoder struct {
	places []external.GeoPlace
}

func (g fakeGeocoder) Search(_ context.Context, query string) ([]external.GeoPlace, error) {
	return g.places, nil
}

type stubZones struct {
	name string
	err  error
}

func (z stubZones) For(lat, lon float64) (string, error) { return z.name, z.err }

func moscowPlaces() []external.GeoPlace {
	return []external.GeoPlace{
		{DisplayName: "Москва, Россия", Lat: 55.7558, Lon: 37.6173, Type: "city"},
	}
}

func newTestFSM() *FSM {
	return NewFSM(fakeGeocoder{places: moscowPlaces()}, stubZones{name: "Europe/Moscow"})
}

func TestFSMFullHappyPath(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 1

	r, _ := fsm.Handle(ctx, chatID, "/birthday")
	if !strings.Contains(r.Text, "дату рождения") {
		t.Fatalf("step 1 = %q, want a date prompt", r.Text)
	}

	r, _ = fsm.Handle(ctx, chatID, "15.05.1990")
	if !strings.Contains(r.Text, "время рождения") {
		t.Fatalf("step 2 = %q, want time prompt", r.Text)
	}

	r, _ = fsm.Handle(ctx, chatID, "14:30")
	if !strings.Contains(r.Text, "каком месте") {
		t.Fatalf("step 3 = %q, want place prompt", r.Text)
	}

	r, _ = fsm.Handle(ctx, chatID, "Москва")
	if !strings.Contains(r.Text, "Проверь данные") {
		t.Fatalf("step 4 = %q, want confirmation", r.Text)
	}
	if r.Done {
		t.Fatal("must not be done before confirmation")
	}

	r, _ = fsm.Handle(ctx, chatID, "Подтвердить")
	if !r.Done {
		t.Fatal("expected Done after confirmation")
	}
	if r.Data.Date.Format("02.01.2006") != "15.05.1990" {
		t.Errorf("date = %s", r.Data.Date.Format("02.01.2006"))
	}
	if r.Data.TimeUnknown || r.Data.BirthTime == nil || r.Data.BirthTime.Format("15:04") != "14:30" {
		t.Errorf("time = %v, unknown=%v", r.Data.BirthTime, r.Data.TimeUnknown)
	}
	if r.Data.Place != "Москва, Россия" || r.Data.TZ != "Europe/Moscow" {
		t.Errorf("place/tz = %s/%s", r.Data.Place, r.Data.TZ)
	}
}

func TestFSMUnknownTime(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 2

	fsm.Handle(ctx, chatID, "/birthday")
	fsm.Handle(ctx, chatID, "15.05.1990")
	fsm.Handle(ctx, chatID, "Не знаю время")
	fsm.Handle(ctx, chatID, "Москва")
	r, _ := fsm.Handle(ctx, chatID, "Подтвердить")

	if !r.Done || !r.Data.TimeUnknown || r.Data.BirthTime != nil {
		t.Fatalf("expected unknown time, got %#v", r.Data)
	}
}

func TestFSMCancelResetsState(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 3

	fsm.Handle(ctx, chatID, "/birthday")
	r, _ := fsm.Handle(ctx, chatID, "/cancel")
	if !strings.Contains(r.Text, "отмен") {
		t.Fatalf("cancel = %q", r.Text)
	}

	// Следующее сообщение начинает заново — с даты, а не с места.
	r, _ = fsm.Handle(ctx, chatID, "hello")
	if !strings.Contains(r.Text, "дату рождения") {
		t.Fatalf("after cancel = %q, want date prompt", r.Text)
	}
}

func TestFSMRejectsBadDate(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 4

	fsm.Handle(ctx, chatID, "/birthday")
	r, _ := fsm.Handle(ctx, chatID, "abc")
	if !strings.Contains(r.Text, "не распознана") {
		t.Fatalf("bad date = %q", r.Text)
	}
	// Состояние не изменилось: следующий мусор снова про дату.
	r, _ = fsm.Handle(ctx, chatID, "отмазка")
	if !strings.Contains(r.Text, "не распознана") {
		t.Fatalf("still in date step, got %q", r.Text)
	}
}

func TestFSMRejectsFutureDate(t *testing.T) {
	fsm := newTestFSM()
	fsm.now = func() time.Time { return time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC) }
	ctx := context.Background()
	const chatID = 5

	fsm.Handle(ctx, chatID, "/birthday")
	r, _ := fsm.Handle(ctx, chatID, "01.01.2030")
	if !strings.Contains(r.Text, "будущем") {
		t.Fatalf("future date = %q, want rejection", r.Text)
	}
}

func TestFSMGeocoderEmptyResult(t *testing.T) {
	fsm := NewFSM(fakeGeocoder{}, stubZones{name: "Europe/Moscow"})
	ctx := context.Background()
	const chatID = 6

	fsm.Handle(ctx, chatID, "/birthday")
	fsm.Handle(ctx, chatID, "15.05.1990")
	fsm.Handle(ctx, chatID, "14:30")
	r, _ := fsm.Handle(ctx, chatID, "Атлантида")
	if !strings.Contains(r.Text, "не нашлось") {
		t.Fatalf("geocoder empty = %q, want not-found", r.Text)
	}
}

func TestFSMTimezoneErrorShowsMessage(t *testing.T) {
	fsm := NewFSM(fakeGeocoder{places: moscowPlaces()}, stubZones{err: errNoZoneTest})
	ctx := context.Background()
	const chatID = 7

	fsm.Handle(ctx, chatID, "/birthday")
	fsm.Handle(ctx, chatID, "15.05.1990")
	fsm.Handle(ctx, chatID, "14:00")
	r, _ := fsm.Handle(ctx, chatID, "Москва")
	if !strings.Contains(r.Text, "таймзон") {
		t.Fatalf("tz error = %q, want timezone message", r.Text)
	}
	if r.Done {
		t.Fatal("must not be done when timezone fails")
	}
}

var errNoZoneTest = errors.New("no zone")

func TestPickPlacePrefersCity(t *testing.T) {
	places := []external.GeoPlace{
		{DisplayName: "Улица Пушкина, Москва", Type: "road"},
		{DisplayName: "Москва, Россия", Type: "city"},
	}
	got, ok := pickPlace(places)
	if !ok || got.DisplayName != "Москва, Россия" {
		t.Fatalf("pickPlace = %v, want the city", got)
	}
}

// «01.01.0000» проходит формат ДД.ММ.ГГГГ, но карту по такой дате не
// посчитать: эфемериды кончаются задолго до нулевого года.
func TestFSMRejectsImpossiblyOldDate(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 42

	fsm.Handle(ctx, chatID, "/birthday")
	r, _ := fsm.Handle(ctx, chatID, "01.01.0000")
	if !strings.Contains(r.Text, "не раньше") {
		t.Fatalf("year zero = %q, want a rejection", r.Text)
	}

	// Шаг не сменился: следующая дата снова разбирается как дата.
	r, _ = fsm.Handle(ctx, chatID, "15.05.1990")
	if !strings.Contains(r.Text, "время рождения") {
		t.Fatalf("after a valid date = %q, want the time step", r.Text)
	}
}

// Отказ на шаге времени обязан нести те же кнопки, что и вопрос: иначе
// «Не знаю время» остаётся в предыдущем сообщении, и до него надо
// доскроллить, чтобы продолжить.
func TestFSMTimeErrorKeepsItsButtons(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 51

	fsm.Handle(ctx, chatID, "/birthday")
	fsm.Handle(ctx, chatID, "15.05.1990")

	r, _ := fsm.Handle(ctx, chatID, "утром где-то")
	if strings.Contains(r.Text, "не разбито") {
		t.Errorf("reply = %q, want plain Russian", r.Text)
	}
	if !strings.Contains(r.Text, "ЧЧ:ММ") {
		t.Errorf("reply = %q, want the format spelled out", r.Text)
	}
	var found bool
	for _, b := range r.Buttons {
		if b == "Не знаю время" {
			found = true
		}
	}
	if !found {
		t.Fatalf("buttons = %v, want «Не знаю время» repeated with the error", r.Buttons)
	}

	// Кнопка работает и после отказа: диалог идёт дальше, к месту рождения.
	r, _ = fsm.Handle(ctx, chatID, "Не знаю время")
	if !strings.Contains(r.Text, "родил") {
		t.Errorf("after the button = %q, want the place step", r.Text)
	}
}

// Из любого отказа должен быть выход кнопкой: тупик заставляет искать команду.
func TestFSMEveryRefusalOffersAWayOut(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 52

	fsm.Handle(ctx, chatID, "/birthday")
	for _, bad := range []string{"вчера", "01.01.0000", "31.12.2099"} {
		r, _ := fsm.Handle(ctx, chatID, bad)
		if len(r.Buttons) == 0 {
			t.Errorf("%q left the user without buttons: %q", bad, r.Text)
		}
	}
}

// Данные партнёра спрашиваются про партнёра, а не про самого человека.
func TestFSMAsksAboutThePartner(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 53

	fsm.ForPartner(chatID)
	r, _ := fsm.Handle(ctx, chatID, "/birthday")
	if !strings.Contains(r.Text, "партнёра") {
		t.Errorf("date step = %q, want it to name the partner", r.Text)
	}

	r, _ = fsm.Handle(ctx, chatID, "15.05.1990")
	if !strings.Contains(r.Text, "партнёра") {
		t.Errorf("time step = %q, want it to name the partner", r.Text)
	}

	r, _ = fsm.Handle(ctx, chatID, "Не знаю время")
	if !strings.Contains(r.Text, "родился партнёр") {
		t.Errorf("place step = %q, want it to ask about the partner", r.Text)
	}

	r, _ = fsm.Handle(ctx, chatID, "Москва")
	if !strings.Contains(r.Text, "Партнёр родил") {
		t.Errorf("summary = %q, want the partner named", r.Text)
	}
}

// Свои данные спрашиваются по-прежнему про себя.
func TestFSMAsksAboutYouByDefault(t *testing.T) {
	fsm := newTestFSM()
	ctx := context.Background()
	const chatID = 54

	r, _ := fsm.Handle(ctx, chatID, "/birthday")
	if strings.Contains(r.Text, "партнёра") {
		t.Errorf("date step = %q, want it to ask about the user", r.Text)
	}
}
