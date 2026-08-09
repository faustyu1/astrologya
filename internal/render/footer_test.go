package render

import (
	"errors"
	"strings"
	"testing"
)

// Реклама бота должна быть в каждом посте канала: канал и бот продают друг
// друга, и пост без ссылки — потерянный вход.
func TestEveryChannelPostCarriesTheBotFooter(t *testing.T) {
	e := NewEmojiRenderer(false)
	link := BotOrderLink("@astro_bot")

	daily, err := RenderDaily(testSnapshot(), testContent(), e, "@astro_bot")
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}
	sky, err := RenderSky(testSkyContent(), e, "@astro_bot")
	if err != nil {
		t.Fatalf("RenderSky: %v", err)
	}
	evening, err := RenderEvening(testEveningSnapshot(),
		EveningContent{CardName: "Маг", CardMeaning: "Смысл", Mood: "Настрой"}, e, "@astro_bot")
	if err != nil {
		t.Fatalf("RenderEvening: %v", err)
	}

	for name, post := range map[string]string{"daily": daily, "sky": sky, "evening": evening} {
		if !strings.Contains(post, link) {
			t.Errorf("%s post is missing the bot link %q:\n%s", name, link, post)
		}
		if !strings.Contains(post, footerText) {
			t.Errorf("%s post is missing the footer text:\n%s", name, post)
		}
	}
}

// Без юзернейма бота ссылки нет: пустой href увёл бы читателя в никуда.
func TestFooterIsOmittedWithoutTheBotUsername(t *testing.T) {
	if got := ChannelFooter(NewEmojiRenderer(false), ""); got != "" {
		t.Errorf("footer = %q, want empty", got)
	}
	if got := BotOrderLink(""); got != "" {
		t.Errorf("link = %q, want empty", got)
	}
}

// Футер добавляется до проверки длины. Иначе подпись, влезшая впритык,
// уходила бы в Telegram уже переполненной — и пост терялся бы целиком.
func TestSkyCaptionCountsTheFooterInTheLimit(t *testing.T) {
	e := NewEmojiRenderer(false)

	c := testSkyContent()
	c.Kp = nil
	c.KpComment = ""
	c.Text = ""

	empty, err := RenderSky(c, e, "")
	if err != nil {
		t.Fatalf("RenderSky: %v", err)
	}
	// Добиваем подпись ровно до потолка Telegram.
	c.Text = strings.Repeat("я", PhotoCaptionLimit-len([]rune(empty)))

	if _, err := RenderSky(c, e, ""); err != nil {
		t.Fatalf("caption at exactly the limit must pass: %v", err)
	}
	if _, err := RenderSky(c, e, "@astro_bot"); !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v, want ErrTooLong — the footer must count", err)
	}
}
