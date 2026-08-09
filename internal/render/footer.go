package render

import (
	"fmt"
	"strings"
)

// footerText — подпись под каждым постом канала.
const footerText = "Личный разбор по твоей карте"

// BotOrderLink — диплинк, который открывает каталог разборов сразу.
// Пустой юзернейм означает, что бот не настроен: ссылки тогда нет.
func BotOrderLink(botUsername string) string {
	if botUsername == "" {
		return ""
	}
	return "https://t.me/" + strings.TrimPrefix(botUsername, "@") + "?start=order"
}

// ChannelFooter — реклама бота в конце поста канала. Добавляется до
// проверки лимита длины: иначе пост, влезший впритык, отвалится уже на
// отправке.
func ChannelFooter(e *EmojiRenderer, botUsername string) string {
	link := BotOrderLink(botUsername)
	if link == "" {
		return ""
	}
	return fmt.Sprintf("\n\n%s <a href=\"%s\">%s</a>", e.Render("bot"), link, footerText)
}
