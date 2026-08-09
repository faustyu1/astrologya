package render

import (
	"fmt"
	"html"
	"strings"
)

// PhotoCaptionLimit — предел Telegram на длину подписи к фото.
const PhotoCaptionLimit = 1024

// PhotoRef — картинка, вкладываемая в пост.
type PhotoRef struct {
	URL    string
	Credit string
}

// SkyContent — содержимое поста sky. Kp и Photo опциональны: внешние
// источники могут быть недоступны, и пост тогда уходит без них.
type SkyContent struct {
	Title     string // событие дня, например «Полнолуние»
	Text      string // текст о событии от модели или фолбэк
	Kp        *float64
	KpComment string
	Photo     *PhotoRef
}

// ErrTooLong переиспользуется из daily.go.

// RenderSky собирает HTML-подпись поста sky. Подпись лимитирована 1024
// символами — это потолок Telegram для подписи к фото.
func RenderSky(c SkyContent, e *EmojiRenderer, botUsername string) (string, error) {
	var b strings.Builder

	fmt.Fprintf(&b, "🌌 <b>Событие дня</b>\n\n")
	if c.Title != "" {
		fmt.Fprintf(&b, "<b>%s</b>\n\n", html.EscapeString(c.Title))
	}

	b.WriteString(html.EscapeString(c.Text))
	b.WriteString("\n")

	if c.Kp != nil {
		fmt.Fprintf(&b, "\n🧲 Kp-индекс: <b>%.0f</b> — %s", *c.Kp, html.EscapeString(c.KpComment))
	}

	if c.Photo != nil {
		fmt.Fprintf(&b, "\n\n%s %s", e.Render("media"), html.EscapeString(c.Photo.Credit))
	}

	b.WriteString(ChannelFooter(e, botUsername))

	out := b.String()
	if n := len([]rune(out)); n > PhotoCaptionLimit {
		return "", fmt.Errorf("%w: %d runes (photo caption limit %d)", ErrTooLong, n, PhotoCaptionLimit)
	}
	return out, nil
}
