package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/external"
	"github.com/faustyu/astrologya/internal/tz"
)

// BirthData — собранные данные рождения.
type BirthData struct {
	Date        time.Time
	TimeUnknown bool
	BirthTime   *time.Time // локальное время рождения (nil если unknown)
	Place       string
	Lat         float64
	Lon         float64
	TZ          string // IANA, например «Europe/Moscow»
}

// Reply — ответ машины состояний: текст, кнопки клавиатуры и результат.
type Reply struct {
	Text    string
	Buttons []string
	// Done и Data заполнены, когда пользователь подтвердил данные рождения.
	Done bool
	Data BirthData
}

// State — стадия диалога.
type state int

const (
	idle state = iota
	waitingDate
	waitingTime
	waitingPlace
	waitingConfirmation
)

// timeButtons — кнопки шага о времени. Повторяются и в отказе: кнопка,
// оставшаяся в предыдущем сообщении, для человека всё равно что пропала.
var timeButtons = []string{"Не знаю время", "Отмена"}

// Geocoder ищет место по тексту.
type Geocoder interface {
	Search(ctx context.Context, query string) ([]external.GeoPlace, error)
}

// FSM — машина состояний сбора данных рождения. Состояния в памяти:
// персональный бот, незавершённый диалог переживает только до рестарта,
// сохранённые карты живут в БД.
type FSM struct {
	mu     sync.Mutex
	states map[int64]state
	drafts map[int64]BirthData
	// partners — у кого сейчас собираются данные партнёра, а не свои.
	// От этого зависят только формулировки: шаги и проверки одни и те же.
	partners map[int64]bool
	geo      Geocoder
	zones    tz.ZoneFinder
	now      func() time.Time
}

// phrasing — тексты шагов для того, чьи данные вводятся. Спрашивать
// «в каком месте ты родился», когда человек вводит данные партнёра для
// совместимости, — верный способ получить чужую карту дважды.
type phrasing struct {
	date        string
	time        string
	place       string
	summaryHead string
}

var selfWords = phrasing{
	date: "Введи дату рождения в формате <b>ДД.ММ.ГГГГ</b>.\n" +
		"Например: <code>15.05.1990</code>",
	time: "Знаешь время рождения? Введи в формате <b>ЧЧ:ММ</b> " +
		"(например <code>14:30</code>), или выбери «Не знаю».",
	place:       "В каком месте ты родился? Напиши город или населённый пункт (например «Москва»).",
	summaryHead: "🗓 Родился(ась)",
}

var partnerWords = phrasing{
	date: "Введи дату рождения партнёра в формате <b>ДД.ММ.ГГГГ</b>.\n" +
		"Например: <code>15.05.1990</code>",
	time: "Знаешь время рождения партнёра? Введи в формате <b>ЧЧ:ММ</b> " +
		"(например <code>14:30</code>), или выбери «Не знаю».",
	place:       "В каком месте родился партнёр? Напиши город или населённый пункт (например «Москва»).",
	summaryHead: "🗓 Партнёр родился(ась)",
}

// words выбирает формулировки для этого диалога.
func (f *FSM) words(chatID int64) phrasing {
	if f.partners[chatID] {
		return partnerWords
	}
	return selfWords
}

// NewFSM создаёт машину состояний. now подменяется в тестах.
func NewFSM(geo Geocoder, zones tz.ZoneFinder) *FSM {
	return &FSM{
		states:   map[int64]state{},
		drafts:   map[int64]BirthData{},
		partners: map[int64]bool{},
		geo:      geo,
		zones:    zones,
		now:      time.Now,
	}
}

// Active сообщает, идёт ли сейчас диалог о данных рождения. Нужен
// маршрутизации: незавершённый диалог важнее прочих веток обработки.
func (f *FSM) Active(chatID int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.states[chatID] != idle
}

// Reset обрывает незавершённый диалог. Кнопка «Ввести данные» должна
// начинать сбор заново, а не подхватывать брошенный на середине.
func (f *FSM) Reset(chatID int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.states, chatID)
	delete(f.drafts, chatID)
	delete(f.partners, chatID)
}

// ForPartner помечает диалог как сбор данных партнёра: меняются только
// формулировки вопросов.
func (f *FSM) ForPartner(chatID int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.partners[chatID] = true
}

// Handle обрабатывает сообщение от пользователя chatID.
func (f *FSM) Handle(ctx context.Context, chatID int64, text string) (Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	text = strings.TrimSpace(text)

	if text == "/cancel" || strings.EqualFold(text, "Отмена") {
		delete(f.states, chatID)
		delete(f.drafts, chatID)
		delete(f.partners, chatID)
		return Reply{Text: "Сбор данных отменён."}, nil
	}

	switch f.states[chatID] {
	case idle:
		return f.start(ctx, chatID)
	case waitingDate:
		return f.date(chatID, text)
	case waitingTime:
		return f.birthTime(chatID, text)
	case waitingPlace:
		return f.place(ctx, chatID, text)
	case waitingConfirmation:
		return f.confirm(chatID, text)
	}
	return f.start(ctx, chatID)
}

func (f *FSM) start(_ context.Context, chatID int64) (Reply, error) {
	f.states[chatID] = waitingDate
	return Reply{Text: f.words(chatID).date, Buttons: []string{"Отмена"}}, nil
}

func (f *FSM) date(chatID int64, text string) (Reply, error) {
	d, err := time.Parse("02.01.2006", text)
	if err != nil {
		return Reply{
			Text: "Дата не распознана. Введи в формате <b>ДД.ММ.ГГГГ</b>.\n" +
				"Например: <code>15.05.1990</code>",
			Buttons: []string{"Отмена"},
		}, nil
	}
	if d.After(f.now()) {
		return Reply{
			Text:    "Дата рождения не может быть в будущем. Попробуй ещё раз.",
			Buttons: []string{"Отмена"},
		}, nil
	}
	// «01.01.0000» формату ДД.ММ.ГГГГ удовлетворяет, поэтому одного разбора
	// мало: с такой датой расчёт упирается в границы эфемерид уже после
	// оплаты. Год отсекаем здесь, пока человек ещё в диалоге.
	if d.Year() < astro.MinChartYear {
		return Reply{
			Text: fmt.Sprintf(
				"Год рождения должен быть не раньше %d. Проверь дату и введи ещё раз.",
				astro.MinChartYear),
			Buttons: []string{"Отмена"},
		}, nil
	}

	dr := f.drafts[chatID]
	dr.Date = d
	f.drafts[chatID] = dr
	f.states[chatID] = waitingTime

	return Reply{Text: f.words(chatID).time, Buttons: timeButtons}, nil
}

func (f *FSM) birthTime(chatID int64, text string) (Reply, error) {
	dr := f.drafts[chatID]

	if strings.EqualFold(text, "Не знаю время") {
		dr.TimeUnknown = true
	} else {
		tm, err := parseTimeHHMM(text)
		if err != nil {
			// Кнопки повторяются вместе с отказом: без них «Не знаю время»
			// остаётся в предыдущем сообщении, и до него надо доскроллить.
			return Reply{
				Text: "Не понял время. Нужен формат <b>ЧЧ:ММ</b> — например " +
					"<code>14:30</code>. Если время неизвестно, нажми «Не знаю время».",
				Buttons: timeButtons,
			}, nil
		}
		tt := time.Date(dr.Date.Year(), dr.Date.Month(), dr.Date.Day(),
			tm.Hour(), tm.Minute(), 0, 0, time.UTC)
		dr.BirthTime = &tt
		dr.TimeUnknown = false
	}

	f.drafts[chatID] = dr
	f.states[chatID] = waitingPlace
	return Reply{Text: f.words(chatID).place, Buttons: []string{"Отмена"}}, nil
}

func (f *FSM) place(ctx context.Context, chatID int64, text string) (Reply, error) {
	if len([]rune(text)) < 2 {
		return Reply{
			Text:    "Это слишком коротко. Напиши название места (например «Москва»).",
			Buttons: []string{"Отмена"},
		}, nil
	}

	places, err := f.geo.Search(ctx, text)
	if err != nil {
		return Reply{
			Text: "Не смог найти это место (внешний поиск недоступен). " +
				"Попробуй ещё раз или напиши точнее.",
			Buttons: []string{"Отмена"},
		}, nil
	}

	place, ok := pickPlace(places)
	if !ok {
		return Reply{
			Text: "Ничего не нашлось по запросу «" + text + "». " +
				"Попробуй другую формулировку.",
			Buttons: []string{"Отмена"},
		}, nil
	}

	tzName, err := f.zones.For(place.Lat, place.Lon)
	if err != nil {
		return Reply{
			Text: "Не смог определить таймзону для «" + place.DisplayName + "». " +
				"Попробуй другое место.",
			Buttons: []string{"Отмена"},
		}, nil
	}

	dr := f.drafts[chatID]
	dr.Place = place.DisplayName
	dr.Lat = place.Lat
	dr.Lon = place.Lon
	dr.TZ = tzName
	f.drafts[chatID] = dr
	f.states[chatID] = waitingConfirmation

	return Reply{
		Text:    "Проверь данные:\n\n" + f.summary(chatID, dr) + "\n\nВсё верно?",
		Buttons: []string{"Подтвердить", "Отмена"},
	}, nil
}

func (f *FSM) confirm(chatID int64, text string) (Reply, error) {
	if !strings.EqualFold(text, "Подтвердить") {
		return Reply{
			Text:    "Нажми «Подтвердить», если всё верно, или «Отмена».",
			Buttons: []string{"Подтвердить", "Отмена"},
		}, nil
	}

	dr := f.drafts[chatID]
	text = f.summary(chatID, dr)
	delete(f.states, chatID)
	delete(f.drafts, chatID)
	delete(f.partners, chatID)

	return Reply{
		Done: true,
		Data: dr,
		Text: text + "\n\nДанные сохранены.",
	}, nil
}

func (f *FSM) summary(chatID int64, b BirthData) string {
	timePart := "время неизвестно"
	if !b.TimeUnknown && b.BirthTime != nil {
		timePart = "в " + b.BirthTime.Format("15:04")
	}
	return fmt.Sprintf("%s: <b>%s</b> %s\n"+
		"📍 Место: <b>%s</b>\n"+
		"🌐 Таймзона: <b>%s</b>",
		f.words(chatID).summaryHead, b.Date.Format("02.01.2006"), timePart, b.Place, b.TZ)
}

func parseTimeHHMM(text string) (time.Time, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(text))
	if err != nil {
		// allow formats like "3:45" too
		parts := strings.SplitN(strings.TrimSpace(text), ":", 2)
		if len(parts) == 2 {
			h, err1 := strconv.Atoi(parts[0])
			m, err2 := strconv.Atoi(parts[1])
			if err1 == nil && err2 == nil && h >= 0 && h <= 23 && m >= 0 && m <= 59 {
				return time.Date(0, 1, 1, h, m, 0, 0, time.UTC), nil
			}
		}
		return time.Time{}, fmt.Errorf("invalid time %q", text)
	}
	return t, nil
}

// pickPlace выбирает из результатов геокодинга первое подходящее место:
// приоритет населённым пунктам (city/town/village), иначе первый результат.
func pickPlace(places []external.GeoPlace) (external.GeoPlace, bool) {
	if len(places) == 0 {
		return external.GeoPlace{}, false
	}
	for _, p := range places {
		switch p.Type {
		case "city", "town", "village", "municipality", "state":
			return p, true
		}
	}
	return places[0], true
}
