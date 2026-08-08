package content

import (
	"context"
	"strings"
	"testing"
)

func TestEveningParsesModelOutput(t *testing.T) {
	stub := &stubCompleter{content: `{"mood":"Завтра будет спокойный день, доверься интуиции."}`}
	g := NewGenerator(stub)

	got, err := g.Evening(context.Background(), testSnapshot())
	if err != nil {
		t.Fatalf("Evening: %v", err)
	}
	if got.CardName == "" {
		t.Error("card name must not be empty")
	}
	if got.Mood == "" {
		t.Error("mood must not be empty")
	}
	if !strings.Contains(stub.lastReq.User, "КАРТА ДНЯ") {
		t.Error("prompt must carry the day's card")
	}
}

func TestEveningRejectsEmptyMood(t *testing.T) {
	g := NewGenerator(&stubCompleter{content: `{"mood":""}`})

	if _, err := g.Evening(context.Background(), testSnapshot()); err == nil {
		t.Fatal("expected an error for empty mood")
	}
}

func TestFallbackEveningIsUsableWithoutLLM(t *testing.T) {
	got := FallbackEvening(testSnapshot())

	if got.CardName == "" {
		t.Error("fallback must carry the card name")
	}
	if got.CardMeaning == "" {
		t.Error("fallback must carry the card meaning")
	}
	if got.Mood == "" {
		t.Error("fallback must carry a mood")
	}
}
