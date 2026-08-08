package astro

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"time"

	swe "github.com/mshafiee/swephgo"
)

const calcFlags = swe.SeflgSwieph | swe.SeflgSpeed

var sweBody = map[Body]int{
	Sun: swe.SeSun, Moon: swe.SeMoon, Mercury: swe.SeMercury, Venus: swe.SeVenus,
	Mars: swe.SeMars, Jupiter: swe.SeJupiter, Saturn: swe.SeSaturn, Uranus: swe.SeUranus,
	Neptune: swe.SeNeptune, Pluto: swe.SePluto, Chiron: swe.SeChiron,
	Lilith: swe.SeMeanApog, NorthNode: swe.SeMeanNode,
}

type BodyPos struct {
	Body       Body    `json:"body"`
	Longitude  float64 `json:"longitude"`
	Sign       Sign    `json:"-"`
	Degree     float64 `json:"degree"`
	Speed      float64 `json:"speed"`
	Retrograde bool    `json:"retrograde"`
}

// Ephemeris — обёртка Swiss Ephemeris. Библиотека держит глобальное
// состояние и сериализует вызовы внутренним мьютексом, поэтому экземпляр
// должен быть один на процесс, а расчёты идти из одной горутины.
type Ephemeris struct {
	mu       sync.Mutex
	ephePath string
}

func NewEphemeris(ephePath string) *Ephemeris {
	e := &Ephemeris{ephePath: ephePath}
	e.setPath()
	return e
}

// setPath задаёт каталог с файлами эфемерид. Нуль в конце обязателен:
// swephgo передаёт срез в C как есть, а swe_set_ephe_path читает его как
// строку.
//
// Вызывать эту функцию перед каждым расчётом нельзя: внутри она делает
// swi_close_keep_topo_etc() — закрывает все открытые файлы и сбрасывает
// загруженные данные планет.
func (e *Ephemeris) setPath() {
	swe.SetEphePath([]byte(e.ephePath + "\x00"))
}

func (e *Ephemeris) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	swe.Close()
}

// JulianDay переводит момент времени в юлианский день по UT.
func JulianDay(t time.Time) float64 {
	u := t.UTC()
	hour := float64(u.Hour()) +
		float64(u.Minute())/60 +
		float64(u.Second())/3600 +
		float64(u.Nanosecond())/3.6e12
	return swe.Julday(u.Year(), int(u.Month()), u.Day(), hour, swe.SeGregCal)
}

// JulianDayToTime — обратное преобразование, нужно для времени точных
// аспектов, восходов и закатов.
func JulianDayToTime(jd float64) time.Time {
	return time.Unix(int64((jd-2440587.5)*86400), 0).UTC()
}

func (e *Ephemeris) Position(t time.Time, b Body) (BodyPos, error) {
	ipl, ok := sweBody[b]
	if !ok {
		return BodyPos{}, fmt.Errorf("astro: unknown body %d", int(b))
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	xx, err := e.calc(t, ipl)
	if err != nil {
		return BodyPos{}, fmt.Errorf("astro: calc %s at %s: %w",
			b, t.UTC().Format(time.RFC3339), err)
	}

	lon := Norm360(xx[0])
	return BodyPos{
		Body:       b,
		Longitude:  lon,
		Sign:       SignOf(lon),
		Degree:     DegreeInSign(lon),
		Speed:      xx[3],
		Retrograde: xx[3] < 0,
	}, nil
}

// calc вызывает swe_calc_ut и при неудаче один раз восстанавливает путь к
// эфемеридам, после чего повторяет расчёт.
//
// Swiss Ephemeris держит всё состояние в глобальной структуре swed. В ходе
// длинных серий расчётов по разным телам путь в ней иногда сбрасывается на
// зашитый по умолчанию — тогда тела без запасного аналитического режима
// (Хирон, Лилит) перестают считаться с ошибкой «file not found», хотя файл
// на месте. Планеты этого не показывают: для них библиотека молча
// откатывается на встроенную теорию Мошье.
//
// Точную причину сброса найти в исходниках библиотеки не удалось, поэтому
// лечим следствие: повторная установка пути переинициализирует swed и
// заново открывает файлы. Стоимость платится только на пути ошибки.
func (e *Ephemeris) calc(t time.Time, ipl int) ([]float64, error) {
	jd := JulianDay(t)

	for attempt := 0; attempt < 2; attempt++ {
		xx := make([]float64, 6)
		// AS_MAXCH в библиотеке равен 256; берём вдвое больше, чтобы
		// длинное сообщение об ошибке не задело соседнюю память.
		serr := make([]byte, 512)

		if rc := swe.CalcUt(jd, ipl, calcFlags, xx, serr); rc >= 0 {
			return xx, nil
		} else if attempt == 0 {
			e.setPath()
			continue
		} else {
			return nil, errors.New(cstring(serr))
		}
	}
	return nil, errors.New("unreachable")
}

func (e *Ephemeris) Positions(t time.Time, bodies ...Body) ([]BodyPos, error) {
	out := make([]BodyPos, 0, len(bodies))
	for _, b := range bodies {
		p, err := e.Position(t, b)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func cstring(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(bytes.TrimSpace(b))
}
