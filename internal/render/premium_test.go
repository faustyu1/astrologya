package render

import (
	"strings"
	"testing"
)

// Отправитель повторяет отклонённое сообщение, просто сняв теги с текста.
// Это правомерно ровно потому, что результат совпадает с рендером при
// выключенном премиуме: если равенство сломается — сломается и откат.
func TestStripPremiumMatchesThePlainRender(t *testing.T) {
	premium, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(true), "@astro_bot")
	if err != nil {
		t.Fatalf("premium render: %v", err)
	}
	if !strings.Contains(premium, "<tg-emoji") {
		t.Fatal("premium render has no custom emoji; the test would prove nothing")
	}

	plain, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(false), "@astro_bot")
	if err != nil {
		t.Fatalf("plain render: %v", err)
	}

	if got := StripPremium(premium); got != plain {
		t.Errorf("stripped premium differs from the plain render:\n%s\n---\n%s", got, plain)
	}
}

func TestStripPremiumLeavesPlainTextAlone(t *testing.T) {
	const text = "Луна в Стрельце 🔮 <b>жирным</b>"
	if got := StripPremium(text); got != text {
		t.Errorf("StripPremium(%q) = %q", text, got)
	}
}
