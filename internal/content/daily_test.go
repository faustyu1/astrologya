package content

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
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

func TestFormatSnapshotDropsSlowBackgroundAspects(t *testing.T) {
	s := testSnapshot()
	// Нептун секстиль Плутон держится месяцами: это не событие суток.
	s.Aspects = append(s.Aspects, astro.Aspect{
		A: astro.Neptune, B: astro.Pluto, Kind: astro.Sextile, Orb: 0.1,
	})

	got := FormatSnapshot(s)
	if strings.Contains(got, "Нептун секстиль Плутон") {
		t.Errorf("a slow outer-planet aspect must not reach the prompt:\n%s", got)
	}
}

func TestFormatSnapshotKeepsSlowAspectWhenExactToday(t *testing.T) {
	s := testSnapshot()
	exact := s.Date.Add(15 * time.Hour)
	s.Aspects = append(s.Aspects, astro.Aspect{
		A: astro.Jupiter, B: astro.Saturn, Kind: astro.Trine, Orb: 0.0, Exact: &exact,
	})

	got := FormatSnapshot(s)
	if !strings.Contains(got, "Юпитер трин Сатурн") {
		t.Errorf("an outer-planet aspect exact today is the day's event and must be kept:\n%s", got)
	}
}

func TestFormatSnapshotSeparatesExactAspectsFromBackground(t *testing.T) {
	s := testSnapshot()
	// В testSnapshot есть Луна квадрат Сатурн, точный в 14:20.
	s.Aspects = append(s.Aspects, astro.Aspect{
		A: astro.Venus, B: astro.Mars, Kind: astro.Square, Orb: 3.6,
	})

	got := FormatSnapshot(s)

	exactIdx := strings.Index(got, "ТОЧНЫЕ АСПЕКТЫ СЕГОДНЯ")
	bgIdx := strings.Index(got, "ФОН")
	if exactIdx < 0 {
		t.Fatalf("missing the exact-aspects section:\n%s", got)
	}
	if bgIdx < 0 {
		t.Fatalf("missing the background section:\n%s", got)
	}
	if exactIdx > bgIdx {
		t.Error("the day's exact aspects must come before the background")
	}

	moonIdx := strings.Index(got, "Луна квадрат Сатурн")
	venusIdx := strings.Index(got, "Венера квадрат Марс")
	if moonIdx < exactIdx || moonIdx > bgIdx {
		t.Error("Moon square Saturn is exact today and belongs to the exact section")
	}
	if venusIdx < bgIdx {
		t.Error("Venus square Mars has no exact time and belongs to the background")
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

func TestDailyRejectsOverlongTexts(t *testing.T) {
	long := strings.Repeat("я", maxSignRunes+1)
	signs := make([]string, 12)
	for i := range signs {
		signs[i] = `"` + long + `"`
	}
	payload := `{"general":"фон","color":"с","number":1,"signs":[` +
		strings.Join(signs, ",") + `]}`

	g := NewGenerator(&stubCompleter{content: payload})
	if _, err := g.Daily(context.Background(), testSnapshot()); err == nil {
		t.Fatal("expected an error when a sign text exceeds the render budget")
	}

	// И то же для общего фона.
	okSigns := make([]string, 12)
	for i := range okSigns {
		okSigns[i] = `"коротко"`
	}
	overGeneral := `{"general":"` + strings.Repeat("я", maxGeneralRunes+1) +
		`","color":"с","number":1,"signs":[` + strings.Join(okSigns, ",") + `]}`

	g = NewGenerator(&stubCompleter{content: overGeneral})
	if _, err := g.Daily(context.Background(), testSnapshot()); err == nil {
		t.Fatal("expected an error when general exceeds the render budget")
	}
}

func TestLengthBudgetFitsTelegramLimit(t *testing.T) {
	// Худший случай: все поля ровно по лимиту. Пост обязан влезть.
	c := render.DailyContent{
		General:     strings.Repeat("я", maxGeneralRunes),
		ColorOfDay:  "серебристый",
		NumberOfDay: 9,
	}
	for i := range c.Signs {
		c.Signs[i] = strings.Repeat("я", maxSignRunes)
	}

	text, err := render.RenderDaily(testSnapshot(), c, render.NewEmojiRenderer(true), "@astro_bot")
	if err != nil {
		t.Fatalf("a payload at the declared budget must render: %v", err)
	}
	t.Logf("worst case renders to %d of %d runes",
		len([]rune(text)), render.TelegramMessageLimit)
}
