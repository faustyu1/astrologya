package render

import (
	"fmt"
	"html"
	"strings"

	"github.com/faustyu/astrologya/internal/astro"
)

// EveningContent — содержимое вечернего поста.
type EveningContent struct {
	CardName    string // карта дня, например «XVI Башня»
	CardMeaning string // короткое значение карты
	Mood        string // «настрой на завтра» от модели или фолбэк
}

// RenderEvening собирает HTML вечернего поста: карта дня, лунный день,
// настрой на завтра и CTA на персональный разбор.
func RenderEvening(s astro.Snapshot, c EveningContent, e *EmojiRenderer, botUsername string) (string, error) {
	local := s.Date.In(astro.Moscow.TZ)

	var b strings.Builder

	fmt.Fprintf(&b, "🃏 <b>%d %s · Карта дня</b>\n\n",
		local.Day(), monthsGenitive[local.Month()-1])

	if c.CardName != "" {
		fmt.Fprintf(&b, "<b>%s</b>\n", html.EscapeString(c.CardName))
	}
	if c.CardMeaning != "" {
		b.WriteString(html.EscapeString(c.CardMeaning))
		b.WriteString("\n\n")
	}

	fmt.Fprintf(&b, "🌙 %d лунный день · Луна в %s\n\n",
		s.Moon.LunarDay, moonSignPrepositional(s.Moon.Sign))

	if c.Mood != "" {
		b.WriteString("<b>Настрой на завтра</b>\n")
		b.WriteString(html.EscapeString(c.Mood))
		b.WriteString("\n\n")
	}

	// Футер уже начинается с пустой строки, поэтому хвостовые переводы
	// строки после блоков поста снимаются — иначе выйдет дыра в три строки.
	out := strings.TrimRight(b.String(), "\n") + ChannelFooter(e, botUsername)
	if n := len([]rune(out)); n > TelegramMessageLimit {
		return "", fmt.Errorf("%w: %d runes", ErrTooLong, n)
	}
	return out, nil
}
