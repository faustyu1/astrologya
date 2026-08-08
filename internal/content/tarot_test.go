package content

import (
	"testing"
	"time"
)

func TestTarotDeckHasSeventyEightCards(t *testing.T) {
	if len(TarotDeck) != 78 {
		t.Fatalf("deck has %d cards, want 78", len(TarotDeck))
	}
	for i, c := range TarotDeck {
		if c.Name == "" {
			t.Errorf("card %d has empty name", i)
		}
		if c.Meaning == "" {
			t.Errorf("card %d (%s) has empty meaning", i, c.Name)
		}
	}
}

func TestCardOfDayIsDeterministic(t *testing.T) {
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	if got, again := CardOfDay(date), CardOfDay(date); got != again {
		t.Errorf("CardOfDay is not deterministic: %s vs %s", got.Name, again.Name)
	}
}

func TestCardOfDaySpreadsOverDeck(t *testing.T) {
	seen := map[TarotCard]bool{}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 100; i++ {
		seen[CardOfDay(base.AddDate(0, 0, i))] = true
	}
	// За 100 дней выборка должна покрыть заметную часть колоды.
	if len(seen) < 20 {
		t.Errorf("only %d distinct cards in 100 days, want at least 20", len(seen))
	}
}

func TestCardOfDayIsWithinDeck(t *testing.T) {
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	card := CardOfDay(date)
	found := false
	for _, c := range TarotDeck {
		if c == card {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("CardOfDay returned %s, not in the deck", card.Name)
	}
}
