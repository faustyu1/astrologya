package render

import (
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/faustyu/astrologya/internal/astro"
)

// TelegramMessageLimit — жёсткий предел Telegram на длину сообщения.
const TelegramMessageLimit = 4096

var ErrTooLong = errors.New("render: message exceeds the Telegram limit")

type DailyContent struct {
	General     string
	Signs       [12]string
	ColorOfDay  string
	NumberOfDay int
}

var monthsGenitive = [...]string{
	"января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря",
}

// RenderDaily собирает HTML главного поста. Тексты от модели экранируются:
// одна забытая угловая скобка в ответе LLM иначе роняет отправку.
func RenderDaily(s astro.Snapshot, c DailyContent, e *EmojiRenderer, botUsername string) (string, error) {
	local := s.Date.In(astro.Moscow.TZ)

	var b strings.Builder

	// Заголовок и подвал держат premium-эмодзи из набора канала: астрологических
	// в нём нет, поэтому дату помечаем календарём, а не 🔮 — иначе утренний пост
	// выделялся обычными символами на фоне остальных.
	fmt.Fprintf(&b, "%s <b>%d %s · Луна в %s</b>\n\n",
		e.Render("calendar"),
		local.Day(), monthsGenitive[local.Month()-1], moonSignPrepositional(s.Moon.Sign))

	b.WriteString(html.EscapeString(c.General))
	b.WriteString("\n\n")

	fmt.Fprintf(&b, "%s <b>Твой знак</b>\n", e.Render("down"))
	b.WriteString("<blockquote expandable>")
	for i, text := range c.Signs {
		sign := astro.Sign(i)
		fmt.Fprintf(&b, "%s <b>%s</b> — %s",
			SignEmoji(sign), sign, html.EscapeString(text))
		if i < len(c.Signs)-1 {
			b.WriteString("\n\n")
		}
	}
	b.WriteString("</blockquote>\n\n")

	fmt.Fprintf(&b, "%s %d лунный день · ☀️ %s–%s · 🔢 Число дня: %d · 🎨 Цвет: %s",
		e.Render("clock"),
		s.Moon.LunarDay,
		s.SunRise.In(astro.Moscow.TZ).Format("15:04"),
		s.SunSet.In(astro.Moscow.TZ).Format("15:04"),
		c.NumberOfDay,
		html.EscapeString(c.ColorOfDay),
	)

	b.WriteString(ChannelFooter(e, botUsername))

	out := b.String()
	if n := len([]rune(out)); n > TelegramMessageLimit {
		return "", fmt.Errorf("%w: %d runes", ErrTooLong, n)
	}
	return out, nil
}

// prepositional — «Луна в Стрельце», а не «Луна в Стрелец».
var prepositional = map[astro.Sign]string{
	astro.Aries: "Овне", astro.Taurus: "Тельце", astro.Gemini: "Близнецах",
	astro.Cancer: "Раке", astro.Leo: "Льве", astro.Virgo: "Деве",
	astro.Libra: "Весах", astro.Scorpio: "Скорпионе", astro.Sagittarius: "Стрельце",
	astro.Capricorn: "Козероге", astro.Aquarius: "Водолее", astro.Pisces: "Рыбах",
}

func moonSignPrepositional(s astro.Sign) string {
	if v, ok := prepositional[s]; ok {
		return v
	}
	return s.String()
}
