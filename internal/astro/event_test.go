package astro

import (
	"testing"
	"time"
)

// dayAt строит снапшот с заданными аспектами и фазой Луны.
func snapWith(aspects []Aspect, moon MoonInfo) Snapshot {
	return Snapshot{
		Date:    time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC),
		Bodies:  []BodyPos{},
		Aspects: aspects,
		Moon:    moon,
	}
}

func exact(hh, mm int) *time.Time {
	t := time.Date(2026, 8, 8, hh, mm, 0, 0, time.UTC)
	return &t
}

func TestEventOfDayPrefersLunarPhase(t *testing.T) {
	// Полнолуние: точная оппозиция Солнце–Луна.
	s := snapWith([]Aspect{
		{A: Sun, B: Moon, Kind: Opposition, Orb: 0.2, Applying: false, Exact: exact(21, 3)},
		{A: Moon, B: Saturn, Kind: Square, Orb: 0.8, Applying: true, Exact: exact(10, 0)},
	}, MoonInfo{Sign: Aquarius, LunarDay: 15})

	ev := EventOfDay(s)
	if ev.Kind != EventFullMoon {
		t.Errorf("kind = %q, want full moon", ev.Kind)
	}
	if ev.At == nil || !ev.At.Equal(*exact(21, 3)) {
		t.Errorf("at = %v, want 21:03", ev.At)
	}
	if ev.Title == "" {
		t.Error("title must not be empty")
	}
}

func TestEventOfDayDetectsNewMoon(t *testing.T) {
	s := snapWith([]Aspect{
		{A: Sun, B: Moon, Kind: Conjunction, Orb: 0.4, Applying: true, Exact: exact(6, 15)},
	}, MoonInfo{Sign: Leo, LunarDay: 1})

	ev := EventOfDay(s)
	if ev.Kind != EventNewMoon {
		t.Errorf("kind = %q, want new moon", ev.Kind)
	}
}

func TestEventOfDayPrefersIngressOverFastAspect(t *testing.T) {
	ingress := time.Date(2026, 8, 8, 17, 30, 0, 0, time.UTC)
	s := snapWith([]Aspect{
		{A: Moon, B: Mercury, Kind: Trine, Orb: 0.5, Applying: true, Exact: exact(9, 0)},
	}, MoonInfo{
		Sign:      Virgo,
		LunarDay:  5,
		IngressAt: ingress,
		NextSign:  Libra,
	})

	ev := EventOfDay(s)
	if ev.Kind != EventIngress {
		t.Errorf("kind = %q, want ingress", ev.Kind)
	}
	if !ev.At.Equal(ingress) {
		t.Errorf("at = %v, want ingress time", ev.At)
	}
	if ev.Title == "" {
		t.Error("title must not be empty")
	}
}

func TestEventOfDayPicksTightestFastAspect(t *testing.T) {
	// Оба точных сегодня, но квадрат с орбисом 0.3 теснее трина с 1.2.
	s := snapWith([]Aspect{
		{A: Moon, B: Saturn, Kind: Trine, Orb: 1.2, Applying: false, Exact: exact(11, 0)},
		{A: Moon, B: Mars, Kind: Square, Orb: 0.3, Applying: true, Exact: exact(14, 0)},
	}, MoonInfo{Sign: Sagittarius, LunarDay: 14})

	ev := EventOfDay(s)
	if ev.Kind != EventAspect {
		t.Errorf("kind = %q, want aspect", ev.Kind)
	}
	if !ev.At.Equal(*exact(14, 0)) {
		t.Errorf("at = %v, want the tightest aspect 14:00", ev.At)
	}
}

func TestEventOfDayIgnoresSlowAspectsWithoutExact(t *testing.T) {
	// Аспект Уран–Нептун без точного времени сегодня — не событие.
	s := snapWith([]Aspect{
		{A: Uranus, B: Neptune, Kind: Sextile, Orb: 0.1, Applying: false},
	}, MoonInfo{Sign: Pisces, LunarDay: 20})

	ev := EventOfDay(s)
	if ev.Kind != EventFallback {
		t.Errorf("kind = %q, want fallback", ev.Kind)
	}
	if ev.Title == "" {
		t.Error("fallback must still describe the sky")
	}
}

func TestEventOfDayFallbackMentionsMoon(t *testing.T) {
	s := snapWith(nil, MoonInfo{Sign: Scorpio, LunarDay: 12})

	ev := EventOfDay(s)
	if ev.Kind != EventFallback {
		t.Errorf("kind = %q, want fallback", ev.Kind)
	}
}

func TestEventOfDayVoidOfCourse(t *testing.T) {
	from := time.Date(2026, 8, 8, 3, 0, 0, 0, time.UTC)
	to := time.Date(2026, 8, 8, 9, 30, 0, 0, time.UTC)
	s := snapWith(nil, MoonInfo{
		Sign:      Capricorn,
		LunarDay:  22,
		IngressAt: to,
		VoidOfCourse: &TimeRange{
			From: from,
			To:   to,
		},
	})

	ev := EventOfDay(s)
	if ev.Kind != EventVoidOfCourse {
		t.Errorf("kind = %q, want void of course", ev.Kind)
	}
	if ev.Description == "" {
		t.Error("description must state the VoC window")
	}
}

// Период без курса есть перед каждой сменой знака. Событием дня он становится,
// только когда приходится на сами сутки: иначе Луна без курса оказывалась
// главной новостью двенадцати дней из четырнадцати.
func TestEventOfDayIgnoresVoidOfCourseOutsideTheDay(t *testing.T) {
	// Сутки снапшота — 8 августа по Москве; период целиком приходится на 9-е.
	from := time.Date(2026, 8, 9, 5, 0, 0, 0, Moscow.TZ)
	to := time.Date(2026, 8, 9, 11, 30, 0, 0, Moscow.TZ)
	s := snapWith([]Aspect{
		{A: Moon, B: Mars, Kind: Square, Orb: 0.3, Applying: true, Exact: exact(14, 0)},
	}, MoonInfo{
		Sign:         Capricorn,
		LunarDay:     22,
		IngressAt:    to,
		VoidOfCourse: &TimeRange{From: from, To: to},
	})

	if ev := EventOfDay(s); ev.Kind != EventAspect {
		t.Errorf("kind = %q, want the aspect of the day", ev.Kind)
	}
}

// Короткий хвост в конце суток тоже не новость дня.
func TestEventOfDayIgnoresShortVoidOfCourse(t *testing.T) {
	from := time.Date(2026, 8, 8, 22, 0, 0, 0, Moscow.TZ)
	to := time.Date(2026, 8, 9, 9, 0, 0, 0, Moscow.TZ)
	s := snapWith([]Aspect{
		{A: Moon, B: Mars, Kind: Square, Orb: 0.3, Applying: true, Exact: exact(14, 0)},
	}, MoonInfo{
		Sign:         Capricorn,
		LunarDay:     22,
		IngressAt:    to,
		VoidOfCourse: &TimeRange{From: from, To: to},
	})

	if ev := EventOfDay(s); ev.Kind != EventAspect {
		t.Errorf("kind = %q, want the aspect of the day", ev.Kind)
	}
}
