package astro

import (
	"math"
	"testing"
	"time"
)

func TestSeparationTakesShorterArc(t *testing.T) {
	for _, tc := range []struct{ a, b, want float64 }{
		{0, 0, 0},
		{10, 40, 30},
		{350, 10, 20},
		{0, 180, 180},
		{0, 200, 160},
	} {
		if got := Separation(tc.a, tc.b); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("Separation(%.0f, %.0f) = %.5f, want %.5f", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestFindAspectsRespectsOrbs(t *testing.T) {
	// Солнце 0°, Марс 92° — квадрат с орбисом 2° (предел 7°).
	// Юпитер 66° — секстиль к Солнцу с орбисом 6°, что за пределом 5°.
	pos := []BodyPos{
		{Body: Sun, Longitude: 0, Speed: 1},
		{Body: Mars, Longitude: 92, Speed: 0.5},
		{Body: Jupiter, Longitude: 66, Speed: 0.1},
	}

	got := FindAspects(pos)

	var square *Aspect
	for i := range got {
		if got[i].Kind == Sextile {
			t.Fatalf("sextile with 6° orb must be rejected, limit is %.0f", Sextile.Orb())
		}
		if got[i].Kind == Square {
			square = &got[i]
		}
	}
	if square == nil {
		t.Fatal("expected Sun square Mars")
	}
	if math.Abs(square.Orb-2) > 1e-9 {
		t.Errorf("orb = %.5f, want 2", square.Orb)
	}
	if square.A != Sun || square.B != Mars {
		t.Errorf("aspect bodies = %s/%s, want Sun/Mars", square.A, square.B)
	}
}

func TestFindAspectsDetectsApplying(t *testing.T) {
	// Солнце 0° со скоростью 1°/сут, Марс 92° со скоростью 0.5°/сут.
	// Разделение 92° уменьшается к точным 90° — аспект сходящийся.
	applying := FindAspects([]BodyPos{
		{Body: Sun, Longitude: 0, Speed: 1},
		{Body: Mars, Longitude: 92, Speed: 0.5},
	})
	if len(applying) != 1 || !applying[0].Applying {
		t.Fatalf("expected one applying aspect, got %#v", applying)
	}

	// Те же тела, но Марс уходит вперёд быстрее — расходящийся.
	separating := FindAspects([]BodyPos{
		{Body: Sun, Longitude: 0, Speed: 0.2},
		{Body: Mars, Longitude: 92, Speed: 0.9},
	})
	if len(separating) != 1 || separating[0].Applying {
		t.Fatalf("expected one separating aspect, got %#v", separating)
	}
}

func TestExactAspectTimeFindsNewMoon(t *testing.T) {
	e := testEphemeris(t)

	// Новолуние 6 января 2000 около 18:14 UT — соединение Солнца и Луны.
	from := time.Date(2000, 1, 5, 0, 0, 0, 0, time.UTC)
	to := time.Date(2000, 1, 8, 0, 0, 0, 0, time.UTC)

	exact, ok, err := e.ExactAspectTime(Sun, Moon, Conjunction, from, to)
	if err != nil {
		t.Fatalf("ExactAspectTime: %v", err)
	}
	if !ok {
		t.Fatal("expected a conjunction in the window")
	}

	sun, err := e.Position(exact, Sun)
	if err != nil {
		t.Fatalf("Position(Sun): %v", err)
	}
	moon, err := e.Position(exact, Moon)
	if err != nil {
		t.Fatalf("Position(Moon): %v", err)
	}
	if sep := Separation(sun.Longitude, moon.Longitude); sep > arcmin {
		t.Errorf("separation at %s = %.5f°, want < 1 arcmin", exact.Format(time.RFC3339), sep)
	}
}
