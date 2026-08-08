package astro

import "time"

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
	dayStart := date.Truncate(24 * time.Hour)
	noon := dayStart.Add(12 * time.Hour)
	dayEnd := dayStart.Add(24 * time.Hour)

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
