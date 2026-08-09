package astro

import (
	"math"
	"testing"
)

func TestNatalChartMoscowPlacidusAtJ2000(t *testing.T) {
	e := testEphemeris(t)

	// 2000-01-01 12:00 UT в Москве — эталонные дома Placidus из спеки.
	n, err := e.NatalChart(j2000, Moscow, false)
	if err != nil {
		t.Fatalf("NatalChart: %v", err)
	}

	if math.Abs(Norm360(n.Ascendant)-87.7883) > arcmin {
		t.Errorf("ascendant = %.5f, want 87.7883", n.Ascendant)
	}
	if math.Abs(Norm360(n.MC)-315.6134) > arcmin {
		t.Errorf("MC = %.5f, want 315.6134", n.MC)
	}
	if len(n.Houses) != 12 {
		t.Fatalf("houses = %d, want 12", len(n.Houses))
	}
	if len(n.Bodies) != len(AllBodies) {
		t.Errorf("bodies = %d, want %d", len(n.Bodies), len(AllBodies))
	}
}

func TestNatalChartAstSign(t *testing.T) {
	e := testEphemeris(t)

	n, err := e.NatalChart(j2000, Moscow, false)
	if err != nil {
		t.Fatalf("NatalChart: %v", err)
	}
	// Асцендент 87.7883° — это 27.79° Близнецов.
	if SignOf(n.Ascendant) != Gemini {
		t.Errorf("asc sign = %s, want Близнецы (87.7883°)", SignOf(n.Ascendant))
	}
}

func TestNatalChartTimeUnknownSkipsHouses(t *testing.T) {
	e := testEphemeris(t)

	n, err := e.NatalChart(j2000, Moscow, true)
	if err != nil {
		t.Fatalf("NatalChart: %v", err)
	}
	if n.TimeUnknown != true {
		t.Error("time_unknown must be true")
	}
	if len(n.Houses) != 0 {
		t.Errorf("houses = %d, want empty when time unknown", len(n.Houses))
	}
	if n.Ascendant != 0 || n.MC != 0 {
		t.Errorf("asc/mc must be zero when time unknown, got %.3f/%.3f", n.Ascendant, n.MC)
	}
	if len(n.Bodies) != len(AllBodies) {
		t.Errorf("bodies = %d, want %d even without time", len(n.Bodies), len(AllBodies))
	}
}

func TestNatalChartHousesAreValidAngles(t *testing.T) {
	e := testEphemeris(t)

	n, err := e.NatalChart(j2000, Moscow, false)
	if err != nil {
		t.Fatalf("NatalChart: %v", err)
	}
	// Все куспиды — нормализованные долготы в [0,360).
	for i, c := range n.Houses {
		if c < 0 || c >= 360 {
			t.Errorf("house %d cusp = %.3f, want [0,360)", i+1, c)
		}
	}
}
