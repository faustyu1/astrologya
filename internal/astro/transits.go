package astro

import (
	"errors"
	"math"
	"slices"
	"time"
)

// transitScanStep — шаг сканирования окна транзитов. Шести часов хватает,
// чтобы не проскочить проход быстрой Луны через орбис, и при этом окно в
// месяц обходится парой сотен вычислений.
const transitScanStep = 6 * time.Hour

// transitRefineSteps — на сколько частей делится окрестность найденного
// минимума при уточнении момента максимального сближения.
const transitRefineSteps = 24

// TransitsTo возвращает аспекты транзитных тел к натальным за окно
// [from, to]. Натальные долготы неподвижны, поэтому ищется момент
// максимального сближения внутри окна: Orb — самый тесный орбис прохода,
// Exact — время этого сближения.
//
// Соглашение о порядке: Aspect.A — транзитное тело, Aspect.B — натальное.
func (e *Ephemeris) TransitsTo(n NatalChart, from, to time.Time) ([]Aspect, error) {
	if !to.After(from) {
		return nil, errors.New("astro: transits: empty window")
	}

	type key struct {
		transit, natal Body
		kind           AspectKind
	}
	best := map[key]Aspect{}
	bestAt := map[key]time.Time{}

	orbAt := func(t time.Time) (map[key]float64, error) {
		pos, err := e.Positions(t, AllBodies...)
		if err != nil {
			return nil, err
		}
		out := map[key]float64{}
		for _, tp := range pos {
			for _, np := range n.Bodies {
				sep := Separation(tp.Longitude, np.Longitude)
				for _, k := range AllAspectKinds {
					orb := math.Abs(sep - k.Angle())
					if orb > k.Orb() {
						continue
					}
					out[key{tp.Body, np.Body, k}] = orb
					break // одна пара тел даёт максимум один аспект
				}
			}
		}
		return out, nil
	}

	for t := from; !t.After(to); t = t.Add(transitScanStep) {
		orbs, err := orbAt(t)
		if err != nil {
			return nil, err
		}
		for k, orb := range orbs {
			if prev, ok := best[k]; ok && prev.Orb <= orb {
				continue
			}
			best[k] = Aspect{A: k.transit, B: k.natal, Kind: k.kind, Orb: orb}
			bestAt[k] = t
		}
	}

	out := make([]Aspect, 0, len(best))
	for k, a := range best {
		at := bestAt[k]

		// Уточняем момент сближения внутри соседних шагов: сетка в шесть
		// часов даёт грубое время, а в тексте разбора стоит дата и час.
		lo := latest(at.Add(-transitScanStep), from)
		hi := earliest(at.Add(transitScanStep), to)
		refined, orb, err := e.refineTransit(k.transit, k.natal, k.kind, n, lo, hi, a.Orb, at)
		if err != nil {
			return nil, err
		}
		a.Orb = orb

		exact := refined
		a.Exact = &exact
		a.Applying = false
		out = append(out, a)
	}

	slices.SortFunc(out, func(x, y Aspect) int {
		if c := cmpFloat(x.Orb, y.Orb); c != 0 {
			return c
		}
		if c := int(x.A) - int(y.A); c != 0 {
			return c
		}
		return int(x.B) - int(y.B)
	})
	return out, nil
}

// refineTransit ищет минимум орбиса на отрезке [lo, hi] равномерным
// перебором. Функция орбиса гладкая внутри прохода, поэтому мельчить
// сильнее нет смысла: точность выходит около четверти часа.
func (e *Ephemeris) refineTransit(
	transit, natal Body, k AspectKind, n NatalChart,
	lo, hi time.Time, bestOrb float64, bestAt time.Time,
) (time.Time, float64, error) {
	natalLon, ok := longitudeOf(n, natal)
	if !ok {
		return bestAt, bestOrb, nil
	}
	if !hi.After(lo) {
		return bestAt, bestOrb, nil
	}

	step := hi.Sub(lo) / transitRefineSteps
	if step <= 0 {
		return bestAt, bestOrb, nil
	}

	for t := lo; !t.After(hi); t = t.Add(step) {
		p, err := e.Position(t, transit)
		if err != nil {
			return time.Time{}, 0, err
		}
		orb := math.Abs(Separation(p.Longitude, natalLon) - k.Angle())
		if orb < bestOrb {
			bestOrb, bestAt = orb, t
		}
	}
	return bestAt, bestOrb, nil
}

// Synastry возвращает аспекты между телами двух карт. Порядок сохраняется:
// Aspect.A — тело первой карты, Aspect.B — тело второй.
func Synastry(a, b NatalChart) []Aspect {
	var out []Aspect
	for _, pa := range a.Bodies {
		for _, pb := range b.Bodies {
			sep := Separation(pa.Longitude, pb.Longitude)
			for _, k := range AllAspectKinds {
				orb := math.Abs(sep - k.Angle())
				if orb > k.Orb() {
					continue
				}
				out = append(out, Aspect{A: pa.Body, B: pb.Body, Kind: k, Orb: orb})
				break
			}
		}
	}

	slices.SortStableFunc(out, func(x, y Aspect) int { return cmpFloat(x.Orb, y.Orb) })
	return out
}

func longitudeOf(n NatalChart, b Body) (float64, bool) {
	for _, p := range n.Bodies {
		if p.Body == b {
			return p.Longitude, true
		}
	}
	return 0, false
}

func cmpFloat(x, y float64) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	default:
		return 0
	}
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
