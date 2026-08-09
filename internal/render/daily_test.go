package render

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
)

func testSnapshot() astro.Snapshot {
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	return astro.Snapshot{
		Date:    date,
		SunRise: date.Add(1*time.Hour + 49*time.Minute),
		SunSet:  date.Add(17*time.Hour + 19*time.Minute),
		Moon: astro.MoonInfo{
			Sign:     astro.Sagittarius,
			LunarDay: 14,
			Phase:    astro.WaxingGibbous,
		},
	}
}

func testContent() DailyContent {
	c := DailyContent{General: "Общий фон дня.", ColorOfDay: "индиго", NumberOfDay: 7}
	for i := range c.Signs {
		c.Signs[i] = "Текст для знака."
	}
	return c
}

func TestRenderDailyIncludesAllTwelveSigns(t *testing.T) {
	got, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}

	for s := astro.Aries; s <= astro.Pisces; s++ {
		if !strings.Contains(got, s.String()) {
			t.Errorf("output is missing sign %s", s)
		}
		if !strings.Contains(got, SignEmoji(s)) {
			t.Errorf("output is missing emoji for %s", s)
		}
	}
}

func TestRenderDailyUsesExpandableBlockquote(t *testing.T) {
	got, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}
	if !strings.Contains(got, "<blockquote expandable>") {
		t.Error("signs must be wrapped in an expandable blockquote")
	}
}

func TestRenderDailyShowsFooterFacts(t *testing.T) {
	got, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}
	for _, want := range []string{"14", "04:49", "20:19", "индиго", "Стрелец"} {
		if !strings.Contains(got, want) {
			t.Errorf("footer is missing %q", want)
		}
	}
}

func TestRenderDailyEscapesUserText(t *testing.T) {
	c := testContent()
	c.General = "Марс <b>против</b> Сатурна & Луны"

	got, err := RenderDaily(testSnapshot(), c, NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}
	if strings.Contains(got, "<b>против</b>") {
		t.Error("model output must be HTML-escaped, otherwise Telegram rejects the message")
	}
	if !strings.Contains(got, "&amp;") {
		t.Error("ampersand must be escaped")
	}
}

func TestRenderDailyRejectsOverlongText(t *testing.T) {
	c := testContent()
	for i := range c.Signs {
		c.Signs[i] = strings.Repeat("я", 400)
	}

	_, err := RenderDaily(testSnapshot(), c, NewEmojiRenderer(false), "@astro_bot")
	if !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v, want ErrTooLong", err)
	}
}
