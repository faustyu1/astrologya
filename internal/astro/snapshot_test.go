package astro

import (
	"testing"
	"time"
)

func TestRiseSetMatchesMoscowReference(t *testing.T) {
	e := testEphemeris(t)

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	rise, set, err := e.RiseSet(date, Moscow)
	if err != nil {
		t.Fatalf("RiseSet: %v", err)
	}

	gotRise := rise.In(Moscow.TZ).Format("15:04")
	gotSet := set.In(Moscow.TZ).Format("15:04")
	if gotRise != "04:49" {
		t.Errorf("sunrise = %s MSK, want 04:49", gotRise)
	}
	if gotSet != "20:19" {
		t.Errorf("sunset = %s MSK, want 20:19", gotSet)
	}
}

func TestDailySnapshotIsComplete(t *testing.T) {
	e := testEphemeris(t)

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	s, err := e.DailySnapshot(date, Moscow)
	if err != nil {
		t.Fatalf("DailySnapshot: %v", err)
	}

	if len(s.Bodies) != len(AllBodies) {
		t.Errorf("bodies = %d, want %d", len(s.Bodies), len(AllBodies))
	}
	if s.SunRise.IsZero() || s.SunSet.IsZero() {
		t.Error("sunrise/sunset must be populated")
	}
	if !s.SunRise.Before(s.SunSet) {
		t.Error("sunrise must precede sunset")
	}
	if s.Moon.LunarDay < 1 || s.Moon.LunarDay > 30 {
		t.Errorf("lunar day = %d, want within [1,30]", s.Moon.LunarDay)
	}
	// Юпитер, Сатурн, Уран, Нептун и Плутон ретроградны почти половину года,
	// поэтому пустой срез допустим, а вот несогласованность — нет.
	for _, b := range s.Retrogrades {
		for _, p := range s.Bodies {
			if p.Body == b && !p.Retrograde {
				t.Errorf("%s listed as retrograde but speed is %+.5f", b, p.Speed)
			}
		}
	}
}

// Регрессия: длинная серия расчётов внутри DailySnapshot сбрасывала путь к
// эфемеридам в глобальном состоянии библиотеки, и Хирон переставал
// считаться. У планет это не проявлялось — они молча уходят на теорию
// Мошье, а у Хирона запасного режима нет.
func TestSnapshotComputesChironAfterLongCallSeries(t *testing.T) {
	e := testEphemeris(t)

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	s, err := e.DailySnapshot(date, Moscow)
	if err != nil {
		t.Fatalf("DailySnapshot: %v", err)
	}

	var chiron *BodyPos
	for i := range s.Bodies {
		if s.Bodies[i].Body == Chiron {
			chiron = &s.Bodies[i]
		}
	}
	if chiron == nil {
		t.Fatal("snapshot has no Chiron")
	}
	if chiron.Longitude == 0 {
		t.Fatal("Chiron longitude is exactly 0 — the calculation silently produced nothing")
	}

	// Ещё один расчёт после снапшота: путь должен остаться рабочим.
	if _, err := e.Position(date, Chiron); err != nil {
		t.Fatalf("Chiron after a full snapshot: %v", err)
	}
}

func TestSnapshotAspectsCarryExactTimeWithinDay(t *testing.T) {
	e := testEphemeris(t)

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	s, err := e.DailySnapshot(date, Moscow)
	if err != nil {
		t.Fatalf("DailySnapshot: %v", err)
	}

	dayEnd := date.Add(24 * time.Hour)
	for _, a := range s.Aspects {
		if a.Exact == nil {
			continue
		}
		if a.Exact.Before(date) || a.Exact.After(dayEnd) {
			t.Errorf("%s %s %s exact at %s, outside the day", a.A, a.Kind, a.B, a.Exact)
		}
	}
}
