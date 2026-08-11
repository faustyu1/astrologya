package astro

import "time"

// DayStart — местная полночь суток, к которым относится момент t.
//
// Truncate(24h) здесь не годится: он режет по абсолютному времени, то есть
// по UTC. Для Москвы это давало сутки с 03:00 до 03:00 и полдень в 15:00 —
// небо считалось не на те часы, а PREVIEW_DATE с полуночной датой уезжал на
// сутки назад.
func DayStart(t time.Time, loc Location) time.Time {
	d := t.In(loc.TZ)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc.TZ)
}

// DayEnd — местная полночь следующих суток. Считается календарно, а не
// прибавлением 24 часов: в сутки с переводом стрелок их 23 или 25.
func DayEnd(dayStart time.Time, loc Location) time.Time {
	d := dayStart.In(loc.TZ)
	return time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc.TZ)
}

// Snapshot — полный набор вычисленных фактов о небе за сутки.
// Именно он сериализуется в промпт, поэтому LLM не изобретает астрономию.
type Snapshot struct {
	Date        time.Time `json:"date"`
	Bodies      []BodyPos `json:"bodies"`
	Aspects     []Aspect  `json:"aspects"`
	Moon        MoonInfo  `json:"moon"`
	SunRise     time.Time `json:"sunrise"`
	SunSet      time.Time `json:"sunset"`
	Retrogrades []Body    `json:"-"`
}

// DailySnapshot считает положение неба на полдень указанных суток и
// проставляет время точных аспектов, попадающих внутрь этих суток.
func (e *Ephemeris) DailySnapshot(date time.Time, loc Location) (Snapshot, error) {
	dayStart := DayStart(date, loc)
	noon := dayStart.Add(12 * time.Hour)
	dayEnd := DayEnd(dayStart, loc)

	bodies, err := e.Positions(noon, AllBodies...)
	if err != nil {
		return Snapshot{}, err
	}

	s := Snapshot{Date: dayStart, Bodies: bodies}
	for _, p := range bodies {
		if p.Retrograde {
			s.Retrogrades = append(s.Retrogrades, p.Body)
		}
	}

	s.Aspects = FindAspects(bodies)
	for i := range s.Aspects {
		a := &s.Aspects[i]
		exact, ok, err := e.ExactAspectTime(a.A, a.B, a.Kind, dayStart, dayEnd)
		if err != nil {
			return Snapshot{}, err
		}
		if ok {
			t := exact
			a.Exact = &t
		}
	}

	if s.Moon, err = e.MoonInfo(noon); err != nil {
		return Snapshot{}, err
	}
	if s.SunRise, s.SunSet, err = e.RiseSet(dayStart, loc); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}
