package content

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/external"
)

func TestSkyPromptCarriesEventAndKp(t *testing.T) {
	stub := &stubCompleter{content: `{"text":"Сегодня Луна в оппозиции с Солнцем — полнолуние в 21:03."}`}
	g := NewGenerator(stub)
	kp := &external.KpReading{Time: time.Now(), Value: 3.33}

	got, err := g.Sky(context.Background(), testSnapshot(), nil, kp)
	if err != nil {
		t.Fatalf("Sky: %v", err)
	}
	if got.Title == "" {
		t.Error("title must not be empty")
	}
	if got.Kp == nil || *got.Kp != 3.33 {
		t.Errorf("kp = %v, want 3.33", got.Kp)
	}
	if got.KpComment == "" {
		t.Error("kp comment must not be empty")
	}

	prompt := stub.lastReq.User
	if !strings.Contains(prompt, "СОБЫТИЕ ДНЯ") {
		t.Error("prompt must contain the day's event")
	}
	if !strings.Contains(prompt, "Kp-индекс") {
		t.Error("prompt must contain the Kp index")
	}
}

func TestSkyWithoutKp(t *testing.T) {
	stub := &stubCompleter{content: `{"text":"Текст события."}`}
	g := NewGenerator(stub)

	got, err := g.Sky(context.Background(), testSnapshot(), nil, nil)
	if err != nil {
		t.Fatalf("Sky: %v", err)
	}
	if got.Kp != nil {
		t.Errorf("kp = %v, want nil when no data", *got.Kp)
	}
}

func TestSkyRejectsEmptyText(t *testing.T) {
	g := NewGenerator(&stubCompleter{content: `{"text":""}`})

	if _, err := g.Sky(context.Background(), testSnapshot(), nil, nil); err == nil {
		t.Fatal("expected an error for empty text")
	}
}

func TestFallbackSkyIsUsableWithoutLLM(t *testing.T) {
	got := FallbackSky(testSnapshot(), nil, nil)

	if got.Title == "" {
		t.Error("fallback must carry the event title")
	}
	if got.Text == "" {
		t.Error("fallback must have text")
	}
	if got.Kp != nil {
		t.Errorf("kp = %v, want nil without data", *got.Kp)
	}
}

func TestFallbackSkyWithKp(t *testing.T) {
	got := FallbackSky(testSnapshot(), nil, &external.KpReading{Value: 6})

	if got.Kp == nil || *got.Kp != 6 {
		t.Errorf("kp = %v, want 6", got.Kp)
	}
	if got.KpComment == "" {
		t.Error("kp comment must not be empty")
	}
}
