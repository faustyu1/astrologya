package astro

import (
	"fmt"
	"time"

	swe "github.com/mshafiee/swephgo"
)

type Location struct {
	Lat float64
	Lon float64
	Alt float64
	TZ  *time.Location
}

// Moscow — опорная точка для постов в канал.
var Moscow = Location{Lat: 55.7558, Lon: 37.6173, Alt: 144, TZ: mustLoad("Europe/Moscow")}

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(fmt.Sprintf("astro: load timezone %s: %v", name, err))
	}
	return loc
}

// Стандартные атмосферные условия для рефракции на горизонте.
const (
	stdPressure = 1013.25
	stdTemp     = 15.0
)

// RiseSet возвращает восход и закат Солнца для суток, начинающихся в date.
func (e *Ephemeris) RiseSet(date time.Time, loc Location) (time.Time, time.Time, error) {
	rise, err := e.riseTrans(date, loc, swe.SeCalcRise)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	set, err := e.riseTrans(date, loc, swe.SeCalcSet)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return rise, set, nil
}

func (e *Ephemeris) riseTrans(date time.Time, loc Location, event int) (time.Time, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	geo := []float64{loc.Lon, loc.Lat, loc.Alt}
	tret := make([]float64, 10)
	serr := make([]byte, 256)

	rc := swe.RiseTrans(
		JulianDay(date), swe.SeSun, nil, swe.SeflgSwieph,
		event|swe.SeBitDiscCenter, geo, stdPressure, stdTemp, tret, serr,
	)
	if rc < 0 {
		return time.Time{}, fmt.Errorf("astro: rise/set: %s", cstring(serr))
	}
	return JulianDayToTime(tret[0]), nil
}
