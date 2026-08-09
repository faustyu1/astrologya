package render

import (
	"errors"
	"strings"
	"testing"
)

func testSkyContent() SkyContent {
	k := 3.0
	return SkyContent{
		Title:     "Полнолуние",
		Text:      "Сегодня полнолуние в 21:03.",
		Kp:        &k,
		KpComment: "спокойно",
	}
}

func TestRenderSkyIncludesEventTitle(t *testing.T) {
	got, err := RenderSky(testSkyContent(), NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderSky: %v", err)
	}
	if !strings.Contains(got, "Полнолуние") {
		t.Error("event title is missing")
	}
	if !strings.Contains(got, "Сегодня полнолуние") {
		t.Error("event text is missing")
	}
}

func TestRenderSkyShowsKpWhenPresent(t *testing.T) {
	got, err := RenderSky(testSkyContent(), NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderSky: %v", err)
	}
	if !strings.Contains(got, "Kp-индекс") || !strings.Contains(got, "спокойно") {
		t.Error("Kp line is missing")
	}
}

func TestRenderSkyOmitsKpWhenAbsent(t *testing.T) {
	c := testSkyContent()
	c.Kp = nil
	c.KpComment = ""

	got, err := RenderSky(c, NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderSky: %v", err)
	}
	if strings.Contains(got, "Kp") {
		t.Errorf("Kp must be omitted when absent:\n%s", got)
	}
}

func TestRenderSkyShowsPhotoCredit(t *testing.T) {
	c := testSkyContent()
	c.Photo = &PhotoRef{URL: "https://example.org/x.jpg", Credit: "NASA · Галактика"}

	got, err := RenderSky(c, NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderSky: %v", err)
	}
	if !strings.Contains(got, "NASA · Галактика") {
		t.Error("photo credit is missing")
	}
}

func TestRenderSkyEscapesText(t *testing.T) {
	c := testSkyContent()
	c.Text = "Луна <b>против</b> Солнца & звёзд"

	got, err := RenderSky(c, NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("RenderSky: %v", err)
	}
	if strings.Contains(got, "<b>против</b>") {
		t.Error("model output must be HTML-escaped")
	}
}

func TestRenderSkyRejectsOverlongCaption(t *testing.T) {
	c := testSkyContent()
	c.Text = strings.Repeat("я", 1200)

	_, err := RenderSky(c, NewEmojiRenderer(false), "@astro_bot")
	if !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v, want ErrTooLong", err)
	}
}
