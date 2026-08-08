package tz

import (
	"testing"
	"time"
)

// stubFinder — лёгкая подмена для тестов: данные tzf не загружаем.
type stubFinder struct{ name string }

func (s stubFinder) For(lat, lon float64) (string, error) {
	return s.name, nil
}

func TestFinderResolvesMoscow(t *testing.T) {
	loc, err := Load("Europe/Moscow")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Москва — UTC+3 круглый год.
	ts := time.Date(2026, 7, 1, 12, 0, 0, 0, loc)
	if _, offset := ts.Zone(); offset != 3*3600 {
		t.Errorf("offset = %d, want 3h (MSK)", offset)
	}
}

func TestLoadRejectsUnknownZone(t *testing.T) {
	if _, err := Load("Not/AZone"); err == nil {
		t.Fatal("expected an error for an unknown timezone")
	}
}

func TestZoneFinderInterfaceAcceptsStub(t *testing.T) {
	// Наш код (FSM) зависит только от интерфейса ZoneFinder, а не от
	// конкретного Finder. Проверяем, что заглушка ему удовлетворяет.
	var zf ZoneFinder = stubFinder{name: "Europe/Moscow"}
	name, err := zf.For(55.75, 37.61)
	if err != nil {
		t.Fatalf("For: %v", err)
	}
	if name != "Europe/Moscow" {
		t.Errorf("name = %q, want Europe/Moscow", name)
	}
}
