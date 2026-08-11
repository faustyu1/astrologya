package astro

import (
	"math"
	"time"
)

type Phase int

const (
	NewMoon Phase = iota
	WaxingCrescent
	FirstQuarter
	WaxingGibbous
	FullMoon
	WaningGibbous
	LastQuarter
	WaningCrescent
)

var phaseNames = [...]string{
	"новолуние", "растущий серп", "первая четверть", "растущая Луна",
	"полнолуние", "убывающая Луна", "последняя четверть", "убывающий серп",
}

func (p Phase) String() string {
	if int(p) < 0 || int(p) >= len(phaseNames) {
		return "неизвестная фаза"
	}
	return phaseNames[p]
}

type TimeRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type MoonInfo struct {
	Sign         Sign       `json:"-"`
	Degree       float64    `json:"degree"`
	Phase        Phase      `json:"-"`
	Illumination float64    `json:"illumination"`
	LunarDay     int        `json:"lunar_day"`
	IngressAt    time.Time  `json:"ingress_at"`
	NextSign     Sign       `json:"-"`
	VoidOfCourse *TimeRange `json:"void_of_course,omitempty"`
}

// vocAspectBodies — тела, аспекты к которым закрывают период Луны без курса.
// Хирон, Лилит и узел в классическом расчёте не участвуют.
var vocAspectBodies = []Body{Sun, Mercury, Venus, Mars, Jupiter, Saturn, Uranus, Neptune, Pluto}

const (
	// Луна проходит знак примерно за 2.5 суток; 3 суток покрывают любой случай.
	ingressSearchWindow = 3 * 24 * time.Hour
	// Синодический месяц — 29.53 суток; ищем новолуние с запасом.
	newMoonSearchWindow = 31 * 24 * time.Hour
	ingressSearchSteps  = 144
)

func (e *Ephemeris) MoonInfo(t time.Time) (MoonInfo, error) {
	moon, err := e.Position(t, Moon)
	if err != nil {
		return MoonInfo{}, err
	}
	sun, err := e.Position(t, Sun)
	if err != nil {
		return MoonInfo{}, err
	}

	elong := Norm360(moon.Longitude - sun.Longitude)

	mi := MoonInfo{
		Sign:         moon.Sign,
		Degree:       moon.Degree,
		Phase:        phaseOf(elong),
		Illumination: (1 - math.Cos(elong*math.Pi/180)) / 2,
		NextSign:     (moon.Sign + 1) % 12,
	}

	if mi.IngressAt, err = e.moonIngress(t); err != nil {
		return MoonInfo{}, err
	}
	if mi.LunarDay, err = e.lunarDay(t); err != nil {
		return MoonInfo{}, err
	}
	if mi.VoidOfCourse, err = e.voidOfCourse(t, mi.IngressAt); err != nil {
		return MoonInfo{}, err
	}
	return mi, nil
}

// phaseOf делит синодический цикл на восемь равных октантов.
func phaseOf(elongation float64) Phase {
	return Phase(int(Norm360(elongation+22.5)/45) % 8)
}

// moonIngress находит момент входа Луны в следующий знак.
func (e *Ephemeris) moonIngress(t time.Time) (time.Time, error) {
	start, err := e.Position(t, Moon)
	if err != nil {
		return time.Time{}, err
	}
	target := (start.Sign + 1) % 12
	// Долгота куспида следующего знака.
	cusp := float64(target) * 30

	// f меняет знак, когда Луна пересекает куспид. Расстояние до куспида
	// измеряется по кратчайшей дуге со знаком, чтобы избежать разрыва в 0°.
	f := func(at time.Time) (float64, error) {
		p, err := e.Position(at, Moon)
		if err != nil {
			return 0, err
		}
		return WrapTo180(p.Longitude - cusp), nil
	}

	step := ingressSearchWindow / ingressSearchSteps
	lo := t
	loVal, err := f(lo)
	if err != nil {
		return time.Time{}, err
	}

	for i := 1; i <= ingressSearchSteps; i++ {
		hi := t.Add(time.Duration(i) * step)
		hiVal, err := f(hi)
		if err != nil {
			return time.Time{}, err
		}
		if loVal < 0 && hiVal >= 0 {
			return bisect(f, lo, hi)
		}
		lo, loVal = hi, hiVal
	}
	return time.Time{}, nil
}

// lunarDay считает сутки от последнего новолуния, начиная с первого.
func (e *Ephemeris) lunarDay(t time.Time) (int, error) {
	f := func(at time.Time) (float64, error) {
		moon, err := e.Position(at, Moon)
		if err != nil {
			return 0, err
		}
		sun, err := e.Position(at, Sun)
		if err != nil {
			return 0, err
		}
		// Элонгация, приведённая к (-180, 180]. Новолуние — переход через
		// ноль снизу вверх; полнолуние даёт разрыв сверху вниз и не ловится.
		return WrapTo180(moon.Longitude - sun.Longitude), nil
	}

	// Идём назад, пока не найдём последний переход через ноль снизу вверх.
	step := newMoonSearchWindow / ingressSearchSteps
	hi := t
	hiVal, err := f(hi)
	if err != nil {
		return 0, err
	}

	for i := 1; i <= ingressSearchSteps; i++ {
		lo := t.Add(-time.Duration(i) * step)
		loVal, err := f(lo)
		if err != nil {
			return 0, err
		}
		if loVal < 0 && hiVal >= 0 {
			newMoon, err := bisect(f, lo, hi)
			if err != nil {
				return 0, err
			}
			return int(t.Sub(newMoon).Hours()/24) + 1, nil
		}
		hi, hiVal = lo, loVal
	}
	return 0, nil
}

// voidOfCourse возвращает промежуток от последнего точного мажорного аспекта
// Луны до её входа в следующий знак. nil, если аспект в текущем знаке ещё
// предстоит или уже вне окна поиска.
func (e *Ephemeris) voidOfCourse(t, ingress time.Time) (*TimeRange, error) {
	if ingress.IsZero() || !ingress.After(t) {
		return nil, nil
	}

	// Ищем последний точный аспект в окне от начала текущего знака до ингресса.
	from := ingress.Add(-ingressSearchWindow)
	var last time.Time

	for _, b := range vocAspectBodies {
		for _, k := range AllAspectKinds {
			exact, ok, err := e.LastExactAspectTime(Moon, b, k, from, ingress)
			if err != nil {
				return nil, err
			}
			if ok && exact.After(last) {
				last = exact
			}
		}
	}

	if last.IsZero() || !last.Before(ingress) {
		return nil, nil
	}
	return &TimeRange{From: last, To: ingress}, nil
}
