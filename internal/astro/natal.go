package astro

import (
	"fmt"
	"time"

	swe "github.com/mshafiee/swephgo"
)

// MinChartYear — нижняя граница даты рождения. Эфемериды считают Хирон
// только с JD 1967601.5 (примерно 675 год), но карта живого человека всё
// равно лежит куда позже, а «01.01.0000», набранное в поле даты, обязано
// отсекаться на вводе, а не падать внутри расчёта.
const MinChartYear = 1900

// NatalChart — натальная карта: положения тел на момент рождения, дома
// Placidus, Асцендент и MC. Если время рождения неизвестно, дома не
// считаются (TimeUnknown=true) — без точного времени их рассчитать нельзя,
// что честно и отражается в промпте.
type NatalChart struct {
	Bodies      []BodyPos
	Houses      []float64 // куспиды Placidus, 1..12; пусто при TimeUnknown
	Ascendant   float64   // долгота Асцендента, [0,360); 0 при TimeUnknown
	MC          float64   // долгота MC, [0,360); 0 при TimeUnknown
	AscSign     Sign      // знак Асцендента
	TimeUnknown bool
}

// NatalChart считает натальную карту для момента и места рождения.
// loc — место рождения с таймзоной, в которой дано время рождения.
func (e *Ephemeris) NatalChart(birth time.Time, loc Location, timeUnknown bool) (NatalChart, error) {
	bodies, err := e.Positions(birth, AllBodies...)
	if err != nil {
		return NatalChart{}, err
	}

	n := NatalChart{
		Bodies:      bodies,
		TimeUnknown: timeUnknown,
	}

	if timeUnknown {
		return n, nil
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	cusps := make([]float64, 13)
	ascmc := make([]float64, 10)
	if rc := swe.Houses(JulianDay(birth), loc.Lat, loc.Lon, int('P'), cusps, ascmc); rc < 0 {
		return NatalChart{}, fmt.Errorf("astro: houses: rc=%d", rc)
	}

	// cusps[0] игнорируется, используются 1..12. ascmc[0] — Асцендент,
	// ascmc[1] — MC.
	n.Houses = append(n.Houses, cusps[1:]...)
	n.Ascendant = Norm360(ascmc[0])
	n.MC = Norm360(ascmc[1])
	n.AscSign = SignOf(n.Ascendant)
	return n, nil
}
