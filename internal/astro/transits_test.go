package astro

import (
	"math"
	"testing"
	"time"
)

func TestTransitsToFindsSunReturningToItsNatalPlace(t *testing.T) {
	e := testEphemeris(t)

	natal, err := e.NatalChart(j2000, Moscow, false)
	if err != nil {
		t.Fatalf("NatalChart: %v", err)
	}

	// Окно начинается ровно в момент рождения карты, значит транзитное
	// Солнце стоит на натальном: соединение с орбисом около нуля.
	from := j2000
	to := j2000.Add(7 * 24 * time.Hour)

	aspects, err := e.TransitsTo(natal, from, to)
	if err != nil {
		t.Fatalf("TransitsTo: %v", err)
	}
	if len(aspects) == 0 {
		t.Fatal("no transits found in a week")
	}

	var found *Aspect
	for i, a := range aspects {
		if a.A == Sun && a.B == Sun && a.Kind == Conjunction {
			found = &aspects[i]
			break
		}
	}
	if found == nil {
		t.Fatal("transiting Sun conjunct natal Sun not found")
	}
	if found.Orb > 0.1 {
		t.Errorf("Sun conjunct natal Sun orb = %.3f, want < 0.1", found.Orb)
	}

	// Результат отсортирован от самого точного аспекта к самому широкому.
	for i := 1; i < len(aspects); i++ {
		if aspects[i-1].Orb > aspects[i].Orb+1e-9 {
			t.Fatalf("aspects not sorted by orb: %.3f before %.3f",
				aspects[i-1].Orb, aspects[i].Orb)
		}
	}
}

func TestTransitsToRejectsEmptyWindow(t *testing.T) {
	e := testEphemeris(t)

	natal, err := e.NatalChart(j2000, Moscow, false)
	if err != nil {
		t.Fatalf("NatalChart: %v", err)
	}
	if _, err := e.TransitsTo(natal, j2000, j2000); err == nil {
		t.Fatal("empty window accepted, want error")
	}
}

func TestSynastryOfIdenticalChartsIsAllConjunctions(t *testing.T) {
	e := testEphemeris(t)

	n, err := e.NatalChart(j2000, Moscow, false)
	if err != nil {
		t.Fatalf("NatalChart: %v", err)
	}

	aspects := Synastry(n, n)
	if len(aspects) < len(AllBodies) {
		t.Fatalf("synastry aspects = %d, want at least %d", len(aspects), len(AllBodies))
	}

	// Одинаковые карты: каждое тело стоит на самом себе.
	for _, b := range AllBodies {
		var self *Aspect
		for i, a := range aspects {
			if a.A == b && a.B == b {
				self = &aspects[i]
				break
			}
		}
		if self == nil {
			t.Errorf("%s: no aspect to itself", b)
			continue
		}
		if self.Kind != Conjunction {
			t.Errorf("%s to itself = %s, want соединение", b, self.Kind)
		}
		if math.Abs(self.Orb) > 1e-6 {
			t.Errorf("%s to itself orb = %.9f, want 0", b, self.Orb)
		}
	}
}

func TestSynastryKeepsOrderOfCharts(t *testing.T) {
	a := NatalChart{Bodies: []BodyPos{{Body: Sun, Longitude: 0}}}
	b := NatalChart{Bodies: []BodyPos{{Body: Moon, Longitude: 180}}}

	aspects := Synastry(a, b)
	if len(aspects) != 1 {
		t.Fatalf("aspects = %d, want 1", len(aspects))
	}
	got := aspects[0]
	if got.A != Sun || got.B != Moon {
		t.Errorf("aspect = %s/%s, want Солнце/Луна", got.A, got.B)
	}
	if got.Kind != Opposition {
		t.Errorf("kind = %s, want оппозиция", got.Kind)
	}
}

func TestSynastrySkipsBodiesOutOfOrb(t *testing.T) {
	a := NatalChart{Bodies: []BodyPos{{Body: Sun, Longitude: 0}}}
	b := NatalChart{Bodies: []BodyPos{{Body: Moon, Longitude: 45}}}

	if aspects := Synastry(a, b); len(aspects) != 0 {
		t.Fatalf("aspects = %d, want 0 (45° is not a major aspect)", len(aspects))
	}
}
