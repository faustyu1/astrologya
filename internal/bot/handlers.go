package bot

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"
)

// StartMessage — ответ на /start: витрина канала и вход в личные разборы.
func StartMessage(channel string) string {
	return fmt.Sprintf(
		"🔮 <b>Привет.</b>\n\n"+
			"Каждое утро в %s выходит гороскоп на день — не переписанный откуда-то, "+
			"а собранный по реальным положениям планет: аспекты, фаза Луны, "+
			"лунный день, восход и закат считаются на момент публикации.\n\n"+
			"Подпишись, чтобы читать по утрам.\n\n"+
			"<b>Личные разборы</b> считаются по твоей карте рождения:\n"+
			"/birthday — оставить дату, время и место рождения;\n"+
			"/order — выбрать разбор, первый прогноз бесплатный;\n"+
			"/invite — позвать друзей и получить карту бесплатно;\n"+
			"/delete_me — удалить все свои данные.",
		channel)
}

// BirthStore — та часть хранилища, которая нужна диалогу о рождении и
// проверке доступа.
type BirthStore interface {
	CreateUser(ctx context.Context, tgID int64, username, firstName string) (int64, error)
	SaveBirth(ctx context.Context, userID int64, b BirthData) (int64, error)
	DeleteUser(ctx context.Context, tgID int64) error
	IsBanned(ctx context.Context, tgID int64) (bool, error)
	// LinkReferral связывает приглашённого с пригласившим по внутренним id.
	LinkReferral(ctx context.Context, inviterID, inviteeID int64) error
	// RefundPayment помечает возврат, банит покупателя и гасит подписку.
	RefundPayment(ctx context.Context, chargeID string) (userID int64, err error)
}

// AdminCommands — админские команды. Реализуется пакетом admin; Handle
// возвращает true, если сообщение было админской командой.
type AdminCommands interface {
	Handle(ctx context.Context, tgID, chatID int64, text string) bool
}

// referralPrefix — параметр диплинка приглашения: t.me/bot?start=ref_<id>.
const referralPrefix = "ref_"

// BannedMessage — единственное, что видит забаненный после возврата.
const BannedMessage = "После возврата платежа доступ к разборам закрыт. " +
	"Если это ошибка — напиши владельцу канала."

// Handler принимает личные сообщения: команды и FSM-диалог. Публикация в
// канал живёт отдельно и от этого цикла не зависит: упавший поллинг не
// должен ломать расписание.
type Handler struct {
	bot     *telego.Bot
	sender  Sender
	channel string
	fsm     *FSM
	store   BirthStore
	orders  *OrderFlow
	botUser string
	admin   AdminCommands
}

// WithAdmin подключает админские команды. Отдельным методом, чтобы владелец
// бота собирался после публикатора, который админке и нужен.
func (h *Handler) WithAdmin(a AdminCommands) *Handler {
	h.admin = a
	return h
}

func NewHandler(b *telego.Bot, s Sender, channel, botUser string,
	fsm *FSM, stores BirthStore, flow *OrderFlow,
) *Handler {
	return &Handler{bot: b, sender: s, channel: channel, botUser: botUser,
		fsm: fsm, store: stores, orders: flow}
}

// Run читает апдейты, пока не закроется контекст.
func (h *Handler) Run(ctx context.Context) error {
	updates, err := h.bot.UpdatesViaLongPolling(ctx, nil)
	if err != nil {
		return fmt.Errorf("bot: long polling: %w", err)
	}

	slog.Info("update polling started")

	for update := range updates {
		switch {
		case update.CallbackQuery != nil:
			h.handleCallback(ctx, update.CallbackQuery)
		case update.PreCheckoutQuery != nil:
			h.handlePreCheckout(ctx, update.PreCheckoutQuery)
		case update.Message != nil && update.Message.Chat.Type == telego.ChatTypePrivate:
			h.handleMessage(ctx, update.Message)
		}
	}
	return nil
}

// buyerOf собирает данные покупателя из сообщения.
func buyerOf(msg *telego.Message) Buyer {
	return Buyer{
		TelegramID: msg.From.ID,
		ChatID:     msg.Chat.ID,
		Username:   msg.From.Username,
		FirstName:  msg.From.FirstName,
	}
}

// handleCallback обрабатывает нажатия кнопок меню товаров.
func (h *Handler) handleCallback(ctx context.Context, q *telego.CallbackQuery) {
	if h.orders == nil || q.Message == nil {
		return
	}
	// Telegram ждёт ответа на callback, иначе кнопка «крутится» у клиента.
	if err := h.orders.ui.AnswerCallback(ctx, q.ID); err != nil {
		slog.Error("answer callback failed", "err", err)
	}

	code, ok := strings.CutPrefix(q.Data, callbackPrefix)
	if !ok {
		return
	}

	buyer := Buyer{
		TelegramID: q.From.ID,
		ChatID:     q.Message.GetChat().ID,
		Username:   q.From.Username,
		FirstName:  q.From.FirstName,
	}
	if err := h.orders.Select(ctx, buyer, code); err != nil {
		slog.Error("product selection failed", "code", code, "err", err)
	}
}

// handlePreCheckout подтверждает счёт до списания звёзд.
func (h *Handler) handlePreCheckout(ctx context.Context, q *telego.PreCheckoutQuery) {
	if h.orders == nil {
		return
	}
	if err := h.orders.PreCheckout(ctx, q.ID, q.InvoicePayload); err != nil {
		slog.Error("pre-checkout failed", "err", err)
	}
}

func (h *Handler) handleMessage(ctx context.Context, msg *telego.Message) {
	// Оплата приходит обычным сообщением с полем successful_payment.
	if msg.SuccessfulPayment != nil {
		h.handlePayment(ctx, msg)
		return
	}

	// Возврат звёзд приходит апдейтом refunded_payment.
	if msg.RefundedPayment != nil {
		h.handleRefund(ctx, msg)
		return
	}

	command := strings.Fields(msg.Text)
	if len(command) == 0 {
		return
	}

	// Отсекаем суффикс вида /start@my_bot, который добавляют клиенты.
	name, _, _ := strings.Cut(command[0], "@")

	// Админские команды разбираются первыми: владелец не банится и в
	// обычные ветки обработки не проваливается.
	if h.admin != nil && h.admin.Handle(ctx, msg.From.ID, msg.Chat.ID, msg.Text) {
		return
	}

	// После возврата платежа доступ закрыт: работает только /start, чтобы
	// человек видел причину, а не молчание бота.
	if name != "/start" && h.banned(ctx, msg.From.ID) {
		h.send(ctx, msg.Chat.ID, BannedMessage)
		return
	}

	var reply string
	switch name {
	case "/start", "/help":
		if h.banned(ctx, msg.From.ID) {
			reply = BannedMessage
			break
		}
		// Диплинк из поста: t.me/bot?start=order открывает каталог сразу.
		if len(command) > 1 && command[1] == "order" && h.orders != nil {
			if err := h.orders.ShowMenu(ctx, msg.Chat.ID); err != nil {
				slog.Error("order menu failed", "err", err)
			}
			return
		}
		// Диплинк приглашения: t.me/bot?start=ref_<id>.
		if len(command) > 1 {
			h.linkReferral(ctx, msg, command[1])
		}
		reply = StartMessage(h.channel)
	case "/invite":
		reply = h.inviteMessage(ctx, msg)
	case "/birthday":
		// Входим в FSM сбора данных рождения.
		h.runFSM(ctx, msg)
		return
	case "/delete_me":
		h.deleteMe(ctx, msg)
		return
	case "/order", "/buy":
		if h.orders == nil {
			reply = "Разборы пока недоступны."
			break
		}
		if err := h.orders.ShowMenu(ctx, msg.Chat.ID); err != nil {
			slog.Error("order menu failed", "err", err)
		}
		return
	default:
		// Незавершённый диалог о рождении важнее всего остального.
		if h.fsm.Active(msg.From.ID) {
			h.runFSM(ctx, msg)
			return
		}
		// Товар мог попросить текст вопроса — тогда это он.
		if h.orders != nil {
			handled, err := h.orders.Question(ctx, buyerOf(msg), msg.Text)
			if err != nil {
				slog.Error("question handling failed", "err", err)
			}
			if handled {
				return
			}
		}
		h.runFSM(ctx, msg)
		return
	}

	if _, err := h.sender.SendHTML(ctx, fmt.Sprintf("%d", msg.Chat.ID), reply); err != nil {
		slog.Error("reply failed", "chat_id", msg.Chat.ID, "err", err)
	}
}

// banned проверяет доступ. Ошибка чтения не должна закрывать бота всем
// подряд, поэтому при сбое считаем, что доступ есть.
func (h *Handler) banned(ctx context.Context, tgID int64) bool {
	if h.store == nil {
		return false
	}
	banned, err := h.store.IsBanned(ctx, tgID)
	if err != nil {
		slog.Error("ban check failed", "tg_id", tgID, "err", err)
		return false
	}
	return banned
}

// linkReferral привязывает пришедшего по ссылке к пригласившему.
func (h *Handler) linkReferral(ctx context.Context, msg *telego.Message, param string) {
	if h.store == nil {
		return
	}
	rest, ok := strings.CutPrefix(param, referralPrefix)
	if !ok {
		return
	}
	inviterID, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return
	}

	inviteeID, err := h.store.CreateUser(ctx, msg.From.ID, msg.From.Username, msg.From.FirstName)
	if err != nil {
		slog.Error("create user failed", "err", err)
		return
	}
	// Самореферал и повторная привязка отклоняются хранилищем — это
	// штатный отказ, а не сбой.
	if err := h.store.LinkReferral(ctx, inviterID, inviteeID); err != nil {
		slog.Info("referral not linked", "inviter", inviterID, "invitee", inviteeID, "reason", err)
	}
}

// inviteMessage выдаёт персональную ссылку приглашения.
func (h *Handler) inviteMessage(ctx context.Context, msg *telego.Message) string {
	if h.store == nil || h.botUser == "" {
		return "Приглашения пока недоступны."
	}
	userID, err := h.store.CreateUser(ctx, msg.From.ID, msg.From.Username, msg.From.FirstName)
	if err != nil {
		slog.Error("create user failed", "err", err)
		return "Не смог собрать ссылку, попробуй позже."
	}

	link := fmt.Sprintf("https://t.me/%s?start=%s%d",
		strings.TrimPrefix(h.botUser, "@"), referralPrefix, userID)
	return fmt.Sprintf(
		"Приводи друзей: трое, кто дойдёт до первого разбора, "+
			"открывают тебе натальную карту бесплатно.\n\n<code>%s</code>", link)
}

// handleRefund закрывает доступ после возврата звёзд (спека §7.2).
func (h *Handler) handleRefund(ctx context.Context, msg *telego.Message) {
	if h.store == nil {
		return
	}
	charge := msg.RefundedPayment.TelegramPaymentChargeID
	if _, err := h.store.RefundPayment(ctx, charge); err != nil {
		slog.Error("refund handling failed", "charge_id", charge, "err", err)
	}
	slog.Info("payment refunded", "charge_id", charge, "tg_id", msg.From.ID)
	h.send(ctx, msg.Chat.ID, "Звёзды возвращены. Доступ к разборам закрыт.")
}

// send отправляет обычный ответ и логирует сбой.
func (h *Handler) send(ctx context.Context, chatID int64, text string) {
	if _, err := h.sender.SendHTML(ctx, strconv.FormatInt(chatID, 10), text); err != nil {
		slog.Error("reply failed", "chat_id", chatID, "err", err)
	}
}

// runFSM прогоняет сообщение через диалог о данных рождения и, если данные
// собраны, возвращает человека к товару, который он выбирал до этого.
func (h *Handler) runFSM(ctx context.Context, msg *telego.Message) {
	r, err := h.fsm.Handle(ctx, msg.From.ID, msg.Text)
	if err != nil {
		slog.Error("birth dialog failed", "err", err)
		return
	}
	h.sendReply(ctx, msg.Chat.ID, r)
	if !r.Done {
		return
	}

	h.saveBirth(ctx, msg, r.Data)
	if h.orders != nil {
		if err := h.orders.Resume(ctx, buyerOf(msg)); err != nil {
			slog.Error("resuming the order failed", "err", err)
		}
	}
}

// handlePayment принимает successful_payment и ставит заказ в очередь.
func (h *Handler) handlePayment(ctx context.Context, msg *telego.Message) {
	if h.orders == nil {
		return
	}
	p := msg.SuccessfulPayment
	if err := h.orders.Paid(ctx, buyerOf(msg), p.InvoicePayload,
		p.TelegramPaymentChargeID, p.TotalAmount); err != nil {
		slog.Error("payment handling failed", "err", err,
			"charge_id", p.TelegramPaymentChargeID)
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
			Keyboard:              [][]telego.KeyboardButton{rows},
			ResizeKeyboard:        true,
			OneTimeKeyboard:       true,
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
