package bot

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/mymmrac/telego"
)

// StartMessage — ответ на /start. Пока это витрина канала: заказ разборов
// появится в следующей фазе, и кнопка под сообщением вырастет отсюда.
func StartMessage(channel string) string {
	return fmt.Sprintf(
		"🔮 <b>Привет.</b>\n\n"+
			"Каждое утро в %s выходит гороскоп на день — не переписанный откуда-то, "+
			"а собранный по реальным положениям планет: аспекты, фаза Луны, "+
			"лунный день, восход и закат считаются на момент публикации.\n\n"+
			"Подпишись, чтобы читать по утрам.\n\n"+
			"Персональные разборы по дате рождения — скоро.",
		channel)
}

// Handler принимает личные сообщения. Публикация в канал живёт отдельно и
// от этого цикла не зависит: упавший поллинг не должен ломать расписание.
type Handler struct {
	bot     *telego.Bot
	sender  Sender
	channel string
}

func NewHandler(b *telego.Bot, s Sender, channel string) *Handler {
	return &Handler{bot: b, sender: s, channel: channel}
}

// Run читает апдейты, пока не закроется контекст.
func (h *Handler) Run(ctx context.Context) error {
	updates, err := h.bot.UpdatesViaLongPolling(ctx, nil)
	if err != nil {
		return fmt.Errorf("bot: long polling: %w", err)
	}

	slog.Info("update polling started")

	for update := range updates {
		if update.Message == nil || update.Message.Chat.Type != telego.ChatTypePrivate {
			continue
		}
		h.handleMessage(ctx, update.Message)
	}
	return nil
}

func (h *Handler) handleMessage(ctx context.Context, msg *telego.Message) {
	command := strings.Fields(msg.Text)
	if len(command) == 0 {
		return
	}

	// Отсекаем суффикс вида /start@my_bot, который добавляют клиенты.
	name, _, _ := strings.Cut(command[0], "@")

	var reply string
	switch name {
	case "/start", "/help":
		reply = StartMessage(h.channel)
	default:
		reply = "Пока я умею только /start. Персональные разборы — скоро."
	}

	chatID := fmt.Sprintf("%d", msg.Chat.ID)
	if _, err := h.sender.SendHTML(ctx, chatID, reply); err != nil {
		slog.Error("reply failed", "chat_id", msg.Chat.ID, "err", err)
	}
}
