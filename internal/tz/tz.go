package tz

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ringsaturn/tzf"
)

// ErrNoTimezone возвращается, если для координат нет данных.
var ErrNoTimezone = errors.New("tz: no timezone found")

// ZoneFinder находит IANA-имя таймзоны по координатам. Интерфейс вынесен,
// чтобы тесты и FSM не тянули тяжёлые встроенные данные tzf.
type ZoneFinder interface {
	For(lat, lon float64) (string, error)
}

// Finder — боевая реализация поверх tzf. Данные планеты (~100 МБ) грузятся
// один раз при первом использовании и держатся до конца процесса.
type Finder struct {
	mu  sync.Mutex
	f   tzf.F
	err error
}

// New возвращает ленивый Finder: данные загружаются при первом вызове For.
func New() *Finder {
	return &Finder{}
}

// For находит таймзону по координатам. Ленивая загрузка данных.
func (f *Finder) For(lat, lon float64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return "", f.err
	}
	if f.f == nil {
		ff, err := tzf.NewDefaultFinder()
		if err != nil {
			f.err = fmt.Errorf("tz: init finder: %w", err)
			return "", f.err
		}
		f.f = ff
	}

	name := f.f.GetTimezoneName(lon, lat)
	if name == "" {
		return "", ErrNoTimezone
	}
	return name, nil
}

// Load возвращает time.Location по IANA-имени таймзоны.
func Load(name string) (*time.Location, error) {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("tz: load location %q: %w", name, err)
	}
	return loc, nil
}
