package astro

import (
	"math"
	"time"
)

type AspectKind int

const (
	Conjunction AspectKind = iota
	Sextile
	Square
	Trine
	Opposition
)

var AllAspectKinds = []AspectKind{Conjunction, Sextile, Square, Trine, Opposition}

var aspectMeta = map[AspectKind]struct {
	name  string
	angle float64
	orb   float64
}{
	Conjunction: {"соединение", 0, 8},
	Sextile:     {"секстиль", 60, 5},
	Square:      {"квадрат", 90, 7},
	Trine:       {"трин", 120, 7},
	Opposition:  {"оппозиция", 180, 8},
}

func (k AspectKind) String() string { return aspectMeta[k].name }
func (k AspectKind) Angle() float64 { return aspectMeta[k].angle }
func (k AspectKind) Orb() float64   { return aspectMeta[k].orb }

type Aspect struct {
	A, B     Body       `json:"-"`
	Kind     AspectKind `json:"-"`
	Orb      float64    `json:"orb"`
	Applying bool       `json:"applying"`
	Exact    *time.Time `json:"exact,omitempty"`
}

// Separation возвращает угловое расстояние по кратчайшей дуге, 0..180.
func Separation(a, b float64) float64 {
	d := Norm360(a - b)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// applyingStep — шаг в сутках для оценки, сходится аспект или расходится.
const applyingStep = 0.01

// FindAspects перебирает все пары тел и возвращает аспекты в пределах орбиса.
func FindAspects(pos []BodyPos) []Aspect {
	var out []Aspect
	for i := 0; i < len(pos); i++ {
		for j := i + 1; j < len(pos); j++ {
			a, b := pos[i], pos[j]
			sep := Separation(a.Longitude, b.Longitude)

			for _, k := range AllAspectKinds {
				orb := math.Abs(sep - k.Angle())
				if orb > k.Orb() {
					continue
				}

				later := Separation(
					a.Longitude+a.Speed*applyingStep,
					b.Longitude+b.Speed*applyingStep,
				)
				out = append(out, Aspect{
					A:        a.Body,
					B:        b.Body,
					Kind:     k,
					Orb:      orb,
					Applying: math.Abs(later-k.Angle()) < orb,
				})
				break // одна пара тел даёт максимум один аспект
			}
		}
	}
	return out
}

// WrapTo180 приводит угол в диапазон (-180, 180].
func WrapTo180(x float64) float64 {
	d := Norm360(x)
	if d > 180 {
		d -= 360
	}
	return d
}

// exactSearchSteps — на сколько отрезков делится окно поиска перед бисекцией.
const exactSearchSteps = 96

// maxCrossingJump отсекает ложные пересечения нуля на разрыве WrapTo180:
// к настоящему точному аспекту функция подходит плавно, а на разрыве
// прыгает сразу через 360°.
const maxCrossingJump = 30.0

// ExactAspectTime ищет момент, когда аспект между телами станет точным.
// Возвращает false, если в окне [from, to] точного аспекта нет.
//
// Separation здесь использовать нельзя: она неотрицательна, поэтому для
// соединения (0°) разность никогда не меняет знак и точный аспект не
// находится. Берём разность долгот со знаком и вычитаем угол аспекта.
// Асимметричные аспекты достигаются двумя способами (+90° и −90°),
// поэтому целей две.
func (e *Ephemeris) ExactAspectTime(a, b Body, k AspectKind, from, to time.Time) (time.Time, bool, error) {
	return e.exactAspectTime(a, b, k, from, to, false)
}

// LastExactAspectTime возвращает последний момент точности аспекта в окне.
//
// Отдельная функция нужна Луне без курса: там важен именно последний аспект
// перед сменой знака, а ExactAspectTime останавливается на первом. Разница
// не косметическая — на первом попадании период «без курса» растягивался до
// сорока часов вместо настоящих трёх.
func (e *Ephemeris) LastExactAspectTime(a, b Body, k AspectKind, from, to time.Time) (time.Time, bool, error) {
	return e.exactAspectTime(a, b, k, from, to, true)
}

func (e *Ephemeris) exactAspectTime(a, b Body, k AspectKind, from, to time.Time, last bool) (time.Time, bool, error) {
	targets := []float64{k.Angle()}
	if k != Conjunction && k != Opposition {
		targets = append(targets, -k.Angle())
	}

	var found time.Time
	for _, target := range targets {
		f := func(t time.Time) (float64, error) {
			pa, err := e.Position(t, a)
			if err != nil {
				return 0, err
			}
			pb, err := e.Position(t, b)
			if err != nil {
				return 0, err
			}
			return WrapTo180(pa.Longitude - pb.Longitude - target), nil
		}

		step := to.Sub(from) / exactSearchSteps
		lo := from
		loVal, err := f(lo)
		if err != nil {
			return time.Time{}, false, err
		}

		for i := 1; i <= exactSearchSteps; i++ {
			hi := from.Add(time.Duration(i) * step)
			hiVal, err := f(hi)
			if err != nil {
				return time.Time{}, false, err
			}

			crosses := (loVal < 0) != (hiVal < 0)
			smooth := math.Abs(loVal) < maxCrossingJump && math.Abs(hiVal) < maxCrossingJump
			if crosses && smooth {
				exact, err := bisect(f, lo, hi)
				if err != nil {
					return time.Time{}, false, err
				}
				if !last {
					return exact, true, nil
				}
				if exact.After(found) {
					found = exact
				}
			}
			lo, loVal = hi, hiVal
		}
	}
	if last && !found.IsZero() {
		return found, true, nil
	}
	return time.Time{}, false, nil
}

// bisect сужает интервал до секунды. f должна менять знак на [lo, hi].
func bisect(f func(time.Time) (float64, error), lo, hi time.Time) (time.Time, error) {
	loVal, err := f(lo)
	if err != nil {
		return time.Time{}, err
	}

	for hi.Sub(lo) > time.Second {
		mid := lo.Add(hi.Sub(lo) / 2)
		midVal, err := f(mid)
		if err != nil {
			return time.Time{}, err
		}
		if (loVal < 0) == (midVal < 0) {
			lo, loVal = mid, midVal
		} else {
			hi = mid
		}
	}
	return lo, nil
}
