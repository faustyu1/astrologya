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
			"Чтобы начать получать подсказки на личные разборы, добавь "+
			"дату рождения — команда /birthday.\n\n"+
			"Персональные разборы по дате рождения — скоро.",
		channel)
}

// BirthStore — та часть хранилища, которая нужна диалогу о рождении.
type BirthStore interface {
	CreateUser(ctx context.Context, tgID int64, username, firstName string) (int64, error)
	SaveBirth(ctx context.Context, userID int64, b BirthData) (int64, error)
	DeleteUser(ctx context.Context, tgID int64) error
}

// Handler принимает личные сообщения: команды и FSM-диалог. Публикация в
// канал живёт отдельно и от этого цикла не зависит: упавший поллинг не
// должен ломать расписание.
type Handler struct {
	bot     *telego.Bot
	sender  Sender
	channel string
	fsm     *FSM
	store   BirthStore
}

func NewHandler(b *telego.Bot, s Sender, channel string, fsm *FSM, stores BirthStore) *Handler {
	return &Handler{bot: b, sender: s, channel: channel, fsm: fsm, store: stores}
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
	case "/birthday":
		// Входим в FSM сбора данных рождения.
		if r, err := h.fsm.Handle(ctx, msg.From.ID, msg.Text); err == nil {
			h.sendReply(ctx, msg.Chat.ID, r)
			if r.Done {
				h.saveBirth(ctx, msg, r.Data)
			}
		}
		return
	case "/delete_me":
		h.deleteMe(ctx, msg)
		return
	default:
		// Если пользователь уже в диалоге — продолжаем FSM.
		if r, err := h.fsm.Handle(ctx, msg.From.ID, msg.Text); err == nil && r.Text != "" {
			h.sendReply(ctx, msg.Chat.ID, r)
			if r.Done {
				h.saveBirth(ctx, msg, r.Data)
			}
			return
		}
		reply = "Пока я умею: /start, /birthday, /delete_me. Персональные разборы — скоро."
	}

	if _, err := h.sender.SendHTML(ctx, fmt.Sprintf("%d", msg.Chat.ID), reply); err != nil {
		slog.Error("reply failed", "chat_id", msg.Chat.ID, "err", err)
	}
}

// sendReply отправляет ответ FSM, при необходимости с клавиатурой.
func (h *Handler) sendReply(ctx context.Context, chatID int64, r Reply) {
	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: chatID},
		Text:      r.Text,
		ParseMode: telego.ModeHTML,
	}
	if len(r.Buttons) > 0 {
		rows := make([]telego.KeyboardButton, 0, len(r.Buttons))
		for _, b := range r.Buttons {
			rows = append(rows, telego.KeyboardButton{Text: b})
		}
		params.ReplyMarkup = &telego.ReplyKeyboardMarkup{
			Keyboard:          [][]telego.KeyboardButton{rows},
			ResizeKeyboard:    true,
			OneTimeKeyboard:   true,
			InputFieldPlaceholder: "Ответ…",
		}
	}
	if _, err := h.bot.SendMessage(ctx, params); err != nil {
		slog.Error("reply failed", "chat_id", chatID, "err", err)
	}
}

// saveBirth создаёт пользователя при необходимости и сохраняет карту рождения.
func (h *Handler) saveBirth(ctx context.Context, msg *telego.Message, data BirthData) {
	if h.store == nil {
		slog.Warn("no store wired; birth data not persisted")
		return
	}

	username := ""
	if msg.From.Username != "" {
		username = msg.From.Username
	}
	userID, err := h.store.CreateUser(ctx, msg.From.ID, username, msg.From.FirstName)
	if err != nil {
		slog.Error("create user failed", "err", err)
		return
	}
	if _, err := h.store.SaveBirth(ctx, userID, data); err != nil {
		slog.Error("save birth failed", "err", err)
	}
}

// deleteMe удаляет пользователя и все его данные каскадом.
func (h *Handler) deleteMe(ctx context.Context, msg *telego.Message) {
	if h.store != nil {
		if err := h.store.DeleteUser(ctx, msg.From.ID); err != nil {
			h.sendReply(ctx, msg.Chat.ID, Reply{Text: "Не смог удалить данные, попробуй позже."})
			return
		}
	}
	h.sendReply(ctx, msg.Chat.ID, Reply{Text: "Твои данные удалены. Чтобы заново — /birthday."})
}
