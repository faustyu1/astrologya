package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/orders"
)

// BirthStore — та часть хранилища, которая нужна диалогу о рождении и
// проверке доступа.
type BirthStore interface {
	CreateUser(ctx context.Context, tgID int64, username, firstName string) (int64, error)
	SaveBirth(ctx context.Context, userID int64, b BirthData) (int64, error)
	IsBanned(ctx context.Context, tgID int64) (bool, error)
	// LatestCharts возвращает id карт рождения, новые первыми: по ним видно,
	// свои данные человек вводит или партнёрские.
	LatestCharts(ctx context.Context, userID int64, limit int) ([]int64, error)
	// LinkReferral связывает приглашённого с пригласившим по внутренним id.
	LinkReferral(ctx context.Context, inviterID, inviteeID int64) error
	// RefundPayment помечает возврат, банит покупателя и гасит подписку.
	// byAdmin — возврат сделал владелец из админки: доступ тогда не трогаем.
	RefundPayment(ctx context.Context, chargeID string) (userID int64, byAdmin bool, err error)
	// RedeemPromo активирует промокод и возвращает код открытого товара.
	// Отказы приходят как ErrPromo* этого пакета.
	RedeemPromo(ctx context.Context, code string, userID int64) (productCode string, err error)
}

// Отказы промокода. Хранилище отвечает своими ошибками, адаптер переводит их
// в эти: тексты для человека живут рядом с экранами, а не рядом с SQL.
var (
	ErrPromoUnknown   = errors.New("bot: promo unknown")
	ErrPromoDisabled  = errors.New("bot: promo disabled")
	ErrPromoExhausted = errors.New("bot: promo exhausted")
	ErrPromoUsed      = errors.New("bot: promo already used")
)

// AdminCommands — админские команды. Реализуется пакетом admin; каждый метод
// возвращает true, если апдейт был админским и обработан.
type AdminCommands interface {
	Handle(ctx context.Context, tgID, chatID int64, text string) bool
	Navigate(ctx context.Context, tgID, chatID int64, messageID int, data string) bool
}

// UI — то, что нужно обработчику: экраны и ответы на нажатия кнопок.
type UI interface {
	MenuUI
	AnswerCallback(ctx context.Context, queryID string) error
}

// referralPrefix — параметр диплинка приглашения: t.me/bot?start=ref_<id>.
const referralPrefix = "ref_"

// promoPrefix — параметр диплинка промокода: t.me/bot?start=promo_<код>.
const promoPrefix = "promo_"

// fsmPrefix помечает кнопки диалога о данных рождения. В callback_data
// уезжает сам текст ответа, поэтому машина состояний остаётся текстовой и
// про кнопки не знает.
const fsmPrefix = "fsm:"

// BannedMessage — единственное, что видит забаненный после возврата.
const BannedMessage = "После возврата платежа доступ к разборам закрыт. " +
	"Если это ошибка — напиши владельцу канала."

// commandScreens — команды, оставшиеся работать без подсказок. В меню
// Telegram их нет, но диплинки из уже опубликованных постов и набранные
// вручную команды по-прежнему открывают нужный экран.
var commandScreens = map[string]string{
	"/order":     screenCatalog,
	"/buy":       screenCatalog,
	"/invite":    screenInvite,
	"/delete_me": screenDelete,
	"/help":      screenHelp,
}

// Handler принимает личные сообщения: кнопки меню и диалог о рождении.
// Публикация в канал живёт отдельно и от этого цикла не зависит: упавший
// поллинг не должен ломать расписание.
type Handler struct {
	bot    *telego.Bot
	sender Sender
	ui     UI
	menu   *Menu
	fsm    *FSM
	store  BirthStore
	orders *OrderFlow
	admin  AdminCommands
}

// WithAdmin подключает админские команды. Отдельным методом, чтобы владелец
// бота собирался после публикатора, который админке и нужен.
func (h *Handler) WithAdmin(a AdminCommands) *Handler {
	h.admin = a
	return h
}

func NewHandler(b *telego.Bot, s Sender, ui UI, menu *Menu,
	fsm *FSM, stores BirthStore, flow *OrderFlow,
) *Handler {
	return &Handler{bot: b, sender: s, ui: ui, menu: menu,
		fsm: fsm, store: stores, orders: flow}
}

// SetupCommands оставляет в меню Telegram единственную команду: всё
// остальное живёт на кнопках.
func (h *Handler) SetupCommands(ctx context.Context) error {
	return h.bot.SetMyCommands(ctx, &telego.SetMyCommandsParams{
		Commands: []telego.BotCommand{{Command: "start", Description: "Открыть меню"}},
	})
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

// buyerOf собирает данные пользователя из сообщения.
func buyerOf(msg *telego.Message) Buyer {
	return Buyer{
		TelegramID: msg.From.ID,
		ChatID:     msg.Chat.ID,
		Username:   msg.From.Username,
		FirstName:  msg.From.FirstName,
	}
}

// handleCallback разводит нажатия кнопок: переходы по меню, ответы диалога
// о рождении и выбор товара.
func (h *Handler) handleCallback(ctx context.Context, q *telego.CallbackQuery) {
	if q.Message == nil {
		return
	}
	// Telegram ждёт ответа на callback, иначе кнопка «крутится» у клиента.
	if h.ui != nil {
		if err := h.ui.AnswerCallback(ctx, q.ID); err != nil {
			slog.Error("answer callback failed", "err", err)
		}
	}

	buyer := Buyer{
		TelegramID: q.From.ID,
		ChatID:     q.Message.GetChat().ID,
		Username:   q.From.Username,
		FirstName:  q.From.FirstName,
	}

	// Кнопки админки разбираются первыми и по своему префиксу: владелец не
	// банится и в пользовательские экраны не проваливается.
	if h.admin != nil && h.admin.Navigate(ctx, buyer.TelegramID, buyer.ChatID,
		q.Message.GetMessageID(), q.Data) {
		return
	}

	if h.banned(ctx, buyer.TelegramID) {
		h.send(ctx, buyer.ChatID, BannedMessage)
		return
	}

	switch {
	case strings.HasPrefix(q.Data, navPrefix):
		h.navigate(ctx, buyer, q.Message.GetMessageID(), q.Data)
	case strings.HasPrefix(q.Data, fsmPrefix):
		answer, _ := strings.CutPrefix(q.Data, fsmPrefix)
		h.runFSM(ctx, buyer, answer)
	case strings.HasPrefix(q.Data, callbackPrefix):
		code, _ := strings.CutPrefix(q.Data, callbackPrefix)
		if h.orders == nil {
			return
		}
		if err := h.orders.Select(ctx, buyer, code); err != nil {
			slog.Error("product selection failed", "code", code, "err", err)
		}
	}
}

// navigate переключает экран меню. Ввод данных рождения экраном не является:
// это разговор, поэтому он начинается новым сообщением.
func (h *Handler) navigate(ctx context.Context, b Buyer, messageID int, data string) {
	if data == navPrefix+screenBirthNew {
		h.startBirth(ctx, b)
		return
	}
	if h.menu == nil {
		return
	}
	if _, err := h.menu.Navigate(ctx, b, messageID, data); err != nil {
		slog.Error("menu navigation failed", "data", data, "err", err)
	}
}

// startBirth начинает сбор данных рождения с чистого листа: кнопка должна
// открывать диалог заново, а не подхватывать брошенный на середине.
//
// Вторая карта заводится только ради совместимости, поэтому вопросы о ней
// задаются про партнёра: «в каком месте ты родился» на этом шаге — верный
// способ получить свою же карту дважды.
func (h *Handler) startBirth(ctx context.Context, b Buyer) {
	h.fsm.Reset(b.TelegramID)
	if h.hasChart(ctx, b) {
		h.fsm.ForPartner(b.TelegramID)
	}
	h.runFSM(ctx, b, "")
}

// hasChart отвечает, есть ли у человека хотя бы одна карта рождения.
// Ошибка чтения не должна ломать диалог: спрашиваем как о своих данных.
func (h *Handler) hasChart(ctx context.Context, b Buyer) bool {
	if h.store == nil {
		return false
	}
	userID, err := h.store.CreateUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		slog.Error("create user failed", "err", err)
		return false
	}
	charts, err := h.store.LatestCharts(ctx, userID, 1)
	if err != nil {
		slog.Error("chart lookup failed", "err", err)
		return false
	}
	return len(charts) > 0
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

	// Админские команды разбираются первыми: владелец не банится и в
	// обычные ветки обработки не проваливается.
	if h.admin != nil && h.admin.Handle(ctx, msg.From.ID, msg.Chat.ID, msg.Text) {
		return
	}

	// Отсекаем суффикс вида /start@my_bot, который добавляют клиенты.
	name, _, _ := strings.Cut(command[0], "@")
	buyer := buyerOf(msg)

	// После возврата платежа доступ закрыт: работает только /start, чтобы
	// человек видел причину, а не молчание бота.
	if h.banned(ctx, buyer.TelegramID) {
		h.send(ctx, buyer.ChatID, BannedMessage)
		return
	}

	if name == "/start" {
		h.start(ctx, buyer, command[1:])
		return
	}
	// Команда без подсказки в меню — открываем соответствующий экран.
	if name == "/birthday" {
		h.startBirth(ctx, buyer)
		return
	}
	if screen, ok := commandScreens[name]; ok {
		h.open(ctx, buyer, screen)
		return
	}

	// Незавершённый диалог о рождении важнее всего остального.
	if h.fsm.Active(buyer.TelegramID) {
		h.runFSM(ctx, buyer, msg.Text)
		return
	}
	// Товар мог попросить текст вопроса — тогда это он.
	if h.orders != nil {
		handled, err := h.orders.Question(ctx, buyer, msg.Text)
		if err != nil {
			slog.Error("question handling failed", "err", err)
		}
		if handled {
			return
		}
	}
	// Свободный текст боту не адресован: показываем меню, чтобы человек не
	// гадал, что сказать.
	h.open(ctx, buyer, screenMain)
}

// start обрабатывает /start вместе с диплинками из постов, приглашений и
// промокодов.
func (h *Handler) start(ctx context.Context, b Buyer, args []string) {
	if len(args) > 0 {
		if args[0] == "order" {
			h.open(ctx, b, screenCatalog)
			return
		}
		if code, ok := strings.CutPrefix(args[0], promoPrefix); ok {
			h.redeemPromo(ctx, b, code)
			return
		}
		h.linkReferral(ctx, b, args[0])
	}
	h.open(ctx, b, screenMain)
}

// redeemPromo активирует промокод из диплинка. Каждый отказ объясняется
// своими словами: «промокод не сработал» человеку ничего не говорит.
func (h *Handler) redeemPromo(ctx context.Context, b Buyer, code string) {
	if h.store == nil {
		return
	}

	userID, err := h.store.CreateUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		slog.Error("create user failed", "err", err)
		return
	}

	productCode, err := h.store.RedeemPromo(ctx, code, userID)
	if err != nil {
		slog.Info("promo not redeemed", "code", code, "tg_id", b.TelegramID, "reason", err)
		h.showPromoResult(ctx, b, promoRefusal(err), false)
		return
	}

	title := productCode
	if p, ok := orders.ByCode(productCode); ok {
		title = p.Title
	}
	slog.Info("promo redeemed", "code", code, "tg_id", b.TelegramID, "product", productCode)
	h.showPromoResult(ctx, b, fmt.Sprintf("🎟 <b>Промокод принят</b>\n\n«%s» — бесплатно. "+
		"Разбор считается по карте рождения: если данных ещё нет, бот спросит их по шагам.",
		title), true)
}

// promoRefusal переводит отказ в человеческий текст.
func promoRefusal(err error) string {
	switch {
	case errors.Is(err, ErrPromoUsed):
		return "Этим промокодом ты уже пользовался — второй раз он не сработает."
	case errors.Is(err, ErrPromoExhausted):
		return "Промокод разобрали: свободных активаций не осталось."
	case errors.Is(err, ErrPromoDisabled):
		return "Промокод больше не действует."
	case errors.Is(err, ErrPromoUnknown):
		return "Такого промокода нет. Проверь ссылку — возможно, она обрезалась."
	}
	return "Промокод не удалось активировать. Попробуй ещё раз чуть позже."
}

// showPromoResult показывает итог активации с выходом дальше по кнопке.
func (h *Handler) showPromoResult(ctx context.Context, b Buyer, text string, ok bool) {
	target := screenMain
	label := "🏠 В меню"
	if ok {
		target, label = screenCatalog, "🔮 Забрать разбор"
	}

	if h.ui == nil {
		h.send(ctx, b.ChatID, text)
		return
	}
	if _, err := h.ui.SendScreen(ctx, b.ChatID, Screen{
		Text: text,
		Rows: [][]MenuButton{{{Text: label, Data: navPrefix + target}}},
	}); err != nil {
		slog.Error("promo reply failed", "err", err)
	}
}

// open показывает экран меню новым сообщением.
func (h *Handler) open(ctx context.Context, b Buyer, screen string) {
	if h.menu == nil {
		return
	}
	if err := h.menu.Open(ctx, b, screen); err != nil {
		slog.Error("opening the menu failed", "screen", screen, "err", err)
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
func (h *Handler) linkReferral(ctx context.Context, b Buyer, param string) {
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

	inviteeID, err := h.store.CreateUser(ctx, b.TelegramID, b.Username, b.FirstName)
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

// handleRefund закрывает доступ после возврата звёзд (спека §7.2). Возврат,
// сделанный владельцем из админки, приходит таким же сообщением — доступ в
// этом случае остаётся, человек ничего не нарушал.
func (h *Handler) handleRefund(ctx context.Context, msg *telego.Message) {
	if h.store == nil {
		return
	}
	charge := msg.RefundedPayment.TelegramPaymentChargeID

	_, byAdmin, err := h.store.RefundPayment(ctx, charge)
	if err != nil {
		slog.Error("refund handling failed", "charge_id", charge, "err", err)
	}
	slog.Info("payment refunded", "charge_id", charge, "tg_id", msg.From.ID, "by_admin", byAdmin)

	if byAdmin {
		h.send(ctx, msg.Chat.ID, "Звёзды за заказ вернулись тебе на счёт.")
		return
	}
	h.send(ctx, msg.Chat.ID, "Звёзды возвращены. Доступ к разборам закрыт.")
}

// send отправляет обычный ответ и логирует сбой.
func (h *Handler) send(ctx context.Context, chatID int64, text string) {
	if _, err := h.sender.SendHTML(ctx, strconv.FormatInt(chatID, 10), text); err != nil {
		slog.Error("reply failed", "chat_id", chatID, "err", err)
	}
}

// runFSM прогоняет ответ через диалог о данных рождения и, если данные
// собраны, возвращает человека к товару, который он выбирал до этого.
func (h *Handler) runFSM(ctx context.Context, b Buyer, text string) {
	r, err := h.fsm.Handle(ctx, b.TelegramID, text)
	if err != nil {
		slog.Error("birth dialog failed", "err", err)
		return
	}
	h.sendReply(ctx, b.ChatID, r)
	if !r.Done {
		return
	}

	h.saveBirth(ctx, b, r.Data)
	if h.orders != nil {
		if err := h.orders.Resume(ctx, b); err != nil {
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

// sendReply отправляет ответ диалога о рождении. Варианты ответа уезжают
// inline-кнопками, а из шага без вариантов всегда есть выход в меню.
func (h *Handler) sendReply(ctx context.Context, chatID int64, r Reply) {
	rows := make([][]MenuButton, 0, len(r.Buttons)+1)
	for _, b := range r.Buttons {
		rows = append(rows, []MenuButton{{Text: b, Data: fsmPrefix + b}})
	}
	if len(r.Buttons) == 0 {
		rows = append(rows, []MenuButton{{Text: "🏠 В меню", Data: navPrefix + screenMain}})
	}

	if h.ui == nil {
		h.send(ctx, chatID, r.Text)
		return
	}
	if _, err := h.ui.SendScreen(ctx, chatID, Screen{Text: r.Text, Rows: rows}); err != nil {
		slog.Error("reply failed", "chat_id", chatID, "err", err)
	}
}

// saveBirth создаёт пользователя при необходимости и сохраняет карту рождения.
func (h *Handler) saveBirth(ctx context.Context, b Buyer, data BirthData) {
	if h.store == nil {
		slog.Warn("no store wired; birth data not persisted")
		return
	}

	userID, err := h.store.CreateUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		slog.Error("create user failed", "err", err)
		return
	}
	if _, err := h.store.SaveBirth(ctx, userID, data); err != nil {
		slog.Error("save birth failed", "err", err)
	}
}
