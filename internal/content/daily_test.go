package content

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
)

func testSnapshot() astro.Snapshot {
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	exact := date.Add(11*time.Hour + 20*time.Minute)
	return astro.Snapshot{
		Date: date,
		Bodies: []astro.BodyPos{
			{Body: astro.Sun, Longitude: 136.2, Sign: astro.Leo, Degree: 16.2, Speed: 0.95},
			{Body: astro.Moon, Longitude: 251.4, Sign: astro.Sagittarius, Degree: 11.4, Speed: 12.1},
			{Body: astro.Saturn, Longitude: 5.5, Sign: astro.Aries, Degree: 5.5, Speed: -0.03, Retrograde: true},
		},
		Aspects: []astro.Aspect{
			{A: astro.Moon, B: astro.Saturn, Kind: astro.Square, Orb: 1.2, Applying: true, Exact: &exact},
		},
		Moon:        astro.MoonInfo{Sign: astro.Sagittarius, LunarDay: 14, Phase: astro.WaxingGibbous, Illumination: 0.82},
		SunRise:     date.Add(1*time.Hour + 49*time.Minute),
		SunSet:      date.Add(17*time.Hour + 19*time.Minute),
		Retrogrades: []astro.Body{astro.Saturn},
	}
}

func TestFormatSnapshotStatesRealFacts(t *testing.T) {
	got := FormatSnapshot(testSnapshot())

	for _, want := range []string{
		"Солнце", "Лев", "Луна", "Стрелец", "Сатурн", "ретроградн",
		"квадрат", "14:20", "14 лунный день",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("snapshot text is missing %q\n---\n%s", want, got)
		}
	}
}

func TestCacheKeyIsStableAndSnapshotDependent(t *testing.T) {
	s := testSnapshot()
	if CacheKey("daily", s) != CacheKey("daily", s) {
		t.Error("CacheKey must be deterministic")
	}

	other := testSnapshot()
	other.Moon.LunarDay = 15
	if CacheKey("daily", s) == CacheKey("daily", other) {
		t.Error("a different snapshot must produce a different cache key")
	}
	if CacheKey("daily", s) == CacheKey("evening", s) {
		t.Error("a different kind must produce a different cache key")
	}
}

type stubCompleter struct {
	content string
	lastReq llm.Request
}

func (s *stubCompleter) Complete(_ context.Context, r llm.Request) (llm.Response, error) {
	s.lastReq = r
	return llm.Response{Content: json.RawMessage(s.content), Model: "stub"}, nil
}

func validPayload() string {
	signs := make([]string, 12)
	for i := range signs {
		signs[i] = `"текст"`
	}
	return `{"general":"фон","color":"индиго","number":7,"signs":[` +
		strings.Join(signs, ",") + `]}`
}

func TestDailyParsesModelOutput(t *testing.T) {
	stub := &stubCompleter{content: validPayload()}
	g := NewGenerator(stub)

	got, err := g.Daily(context.Background(), testSnapshot())
	if err != nil {
		t.Fatalf("Daily: %v", err)
	}
	if got.General != "фон" || got.ColorOfDay != "индиго" || got.NumberOfDay != 7 {
		t.Errorf("content = %#v", got)
	}
	for i, s := range got.Signs {
		if s == "" {
			t.Errorf("sign %d is empty", i)
		}
	}
	if !strings.Contains(stub.lastReq.User, "Сатурн") {
		t.Error("the prompt must carry the computed snapshot")
	}
	if stub.lastReq.CacheKey == "" {
		t.Error("the request must carry a cache key")
	}
}

func TestDailyRejectsWrongSignCount(t *testing.T) {
	g := NewGenerator(&stubCompleter{content: `{"general":"ф","color":"с","number":1,"signs":["a","b"]}`})

	if _, err := g.Daily(context.Background(), testSnapshot()); err == nil {
		t.Fatal("expected an error when the model returns fewer than 12 signs")
	}
}

func TestFallbackContentIsUsableWithoutLLM(t *testing.T) {
	c := FallbackContent(testSnapshot())

	if c.General == "" {
		t.Error("fallback must describe the sky")
	}
	if !strings.Contains(c.General, "Стрелец") && !strings.Contains(c.General, "Стрельце") {
		t.Errorf("fallback must mention the moon sign: %q", c.General)
	}
	for i, s := range c.Signs {
		if s == "" {
			t.Errorf("fallback sign %d is empty", i)
		}
	}
}
