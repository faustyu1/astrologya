package astro

import (
	"math"
	"os"
	"testing"
	"time"
)

const arcmin = 1.0 / 60.0

func testEphemeris(t *testing.T) *Ephemeris {
	t.Helper()
	path := os.Getenv("SWE_EPHE_PATH")
	if path == "" {
		t.Skip("SWE_EPHE_PATH not set; run tests inside Docker")
	}
	e := NewEphemeris(path)
	t.Cleanup(e.Close)
	return e
}

// j2000 — 2000-01-01 12:00 UT, JD 2451545.0.
var j2000 = time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC)

func TestJulianDayAtJ2000(t *testing.T) {
	if got := JulianDay(j2000); math.Abs(got-2451545.0) > 1e-6 {
		t.Fatalf("JulianDay = %.6f, want 2451545.0", got)
	}
}

func TestPositionsMatchReferenceEphemeris(t *testing.T) {
	e := testEphemeris(t)

	for _, tc := range []struct {
		body Body
		lon  float64
	}{
		{Sun, 280.36892},
		{Moon, 223.32375},
		{Mercury, 271.88928},
		{Pluto, 251.45478},
		{Chiron, 251.61763},
		{NorthNode, 125.04065},
		{Lilith, 263.46433},
	} {
		pos, err := e.Position(j2000, tc.body)
		if err != nil {
			t.Fatalf("Position(%s): %v", tc.body, err)
		}
		if math.Abs(pos.Longitude-tc.lon) > arcmin {
			t.Errorf("%s longitude = %.5f, want %.5f", tc.body, pos.Longitude, tc.lon)
		}
	}
}

func TestNorthNodeIsRetrograde(t *testing.T) {
	e := testEphemeris(t)
	pos, err := e.Position(j2000, NorthNode)
	if err != nil {
		t.Fatalf("Position: %v", err)
	}
	if !pos.Retrograde || pos.Speed >= 0 {
		t.Fatalf("node speed = %+.5f, retrograde = %v; want negative speed and retrograde",
			pos.Speed, pos.Retrograde)
	}
}

func TestSignOfAndDegreeInSign(t *testing.T) {
	for _, tc := range []struct {
		lon  float64
		sign Sign
		deg  float64
	}{
		{0, Aries, 0},
		{29.99, Aries, 29.99},
		{30, Taurus, 0},
		{223.32375, Scorpio, 13.32375},
		{359.5, Pisces, 29.5},
		{-1, Pisces, 29},
	} {
		if got := SignOf(tc.lon); got != tc.sign {
			t.Errorf("SignOf(%.5f) = %s, want %s", tc.lon, got, tc.sign)
		}
		if got := DegreeInSign(tc.lon); math.Abs(got-tc.deg) > 1e-9 {
			t.Errorf("DegreeInSign(%.5f) = %.5f, want %.5f", tc.lon, got, tc.deg)
		}
	}
}
