package render

import "regexp"

// premiumTag ловит уже отрендеренный premium-эмодзи вместе с его фолбэком.
// Содержимое тега — обычный символ: Telegram показывает его клиентам,
// которые custom emoji не умеют.
var premiumTag = regexp.MustCompile(`<tg-emoji emoji-id="[0-9]+">(.*?)</tg-emoji>`)

// StripPremium убирает premium-эмодзи, оставляя обычные символы. Результат
// совпадает с тем, что дал бы рендер с выключенным premium: фолбэк лежит
// внутри тега. Нужен, чтобы переотправить сообщение, которое Telegram
// отклонил из-за custom emoji, не собирая текст заново.
func StripPremium(text string) string {
	return premiumTag.ReplaceAllString(text, "$1")
}
