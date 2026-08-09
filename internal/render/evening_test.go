package render

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
)

func testEveningSnapshot() astro.Snapshot {
	return astro.Snapshot{
		Date: time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC),
		Moon: astro.MoonInfo{
			Sign:     astro.Sagittarius,
			LunarDay: 14,
		},
	}
}

func TestRenderEveningIncludesCardAndMood(t *testing.T) {
	c := EveningContent{
		CardName:    "XVI Башня",
		CardMeaning: "Резкие перемены расчищают дорогу.",
		Mood:        "Завтра выдохни и начни с малого.",
	}

	got, err := RenderEvening(testEveningSnapshot(), c, NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderEvening: %v", err)
	}
	for _, want := range []string{"XVI Башня", "Резкие перемены", "14 лунный день",
		"Стрельце", "Завтра выдохни", BotOrderLink("@astro_bot")} {
		if !strings.Contains(got, want) {
			t.Errorf("output is missing %q\n---\n%s", want, got)
		}
	}
}

func TestRenderEveningEscapesText(t *testing.T) {
	c := EveningContent{
		CardName:    "Маг",
		CardMeaning: "Сила <b>воли</b> & терпения",
		Mood:        "Не <i>торопись</i>",
	}

	got, err := RenderEvening(testEveningSnapshot(), c, NewEmojiRenderer(false), "")
	if err != nil {
		t.Fatalf("RenderEvening: %v", err)
	}
	if strings.Contains(got, "<b>воли</b>") || strings.Contains(got, "<i>торопись</i>") {
		t.Error("text must be HTML-escaped")
	}
}

func TestRenderEveningOmitsCTAWhenNoBot(t *testing.T) {
	c := EveningContent{CardName: "Маг", CardMeaning: "Смысл", Mood: "Настроение"}
	got, err := RenderEvening(testEveningSnapshot(), c, NewEmojiRenderer(false), "")
	if err != nil {
		t.Fatalf("RenderEvening: %v", err)
	}
	if strings.Contains(got, footerText) {
		t.Error("CTA must be omitted when bot username is unknown")
	}
}

func TestRenderEveningRejectsOverlongText(t *testing.T) {
	c := EveningContent{
		CardName:    "Маг",
		CardMeaning: "Смысл",
		Mood:        strings.Repeat("я", 5000),
	}

	_, err := RenderEvening(testEveningSnapshot(), c, NewEmojiRenderer(false), "@bot")
	if !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v, want ErrTooLong", err)
	}
}
