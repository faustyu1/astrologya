package astro

import (
	"bytes"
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
	mu sync.Mutex
}

func NewEphemeris(ephePath string) *Ephemeris {
	swe.SetEphePath([]byte(ephePath))
	return &Ephemeris{}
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

	xx := make([]float64, 6)
	serr := make([]byte, 256)
	if rc := swe.CalcUt(JulianDay(t), ipl, calcFlags, xx, serr); rc < 0 {
		return BodyPos{}, fmt.Errorf("astro: calc %s: %s", b, cstring(serr))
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
