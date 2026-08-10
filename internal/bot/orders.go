package bot

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"github.com/faustyu/astrologya/internal/orders"
)

// callbackPrefix помечает нажатия кнопок меню товаров.
const callbackPrefix = "order:"

// invoicePayload связывает счёт Telegram с нашим заказом.
func invoicePayload(orderID int64) string { return fmt.Sprintf("order:%d", orderID) }

func parseInvoicePayload(payload string) (int64, bool) {
	rest, ok := strings.CutPrefix(payload, "order:")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

// Buyer — тот, кто нажал кнопку.
type Buyer struct {
	TelegramID int64
	ChatID     int64
	Username   string
	FirstName  string
}

// OrderUI — то, что умеет Telegram: экраны, счета и ответы на запросы.
// Вынесено интерфейсом, чтобы поток заказа тестировался без сети.
type OrderUI interface {
	SendScreen(ctx context.Context, chatID int64, s Screen) (int, error)
	EditScreen(ctx context.Context, chatID int64, messageID int, s Screen) error
	SendInvoice(ctx context.Context, chatID int64, title, description, payload string, stars int) error
	AnswerPreCheckout(ctx context.Context, queryID string, ok bool, message string) error
	AnswerCallback(ctx context.Context, queryID string) error
}

// OrderStore — та часть хранилища, которая нужна потоку заказа.
// Типы примитивные: пакет bot не знает про схему БД.
type OrderStore interface {
	EnsureUser(ctx context.Context, tgID int64, username, firstName string) (int64, error)
	// LatestCharts возвращает id карт рождения пользователя, новые первыми.
	LatestCharts(ctx context.Context, userID int64, limit int) ([]int64, error)
	FreeTransitUsed(ctx context.Context, userID int64) (bool, error)
	CreateOrder(ctx context.Context, userID int64, code, status string,
		chartID, partnerChartID *int64, payload string) (int64, error)
	MarkOrderPaid(ctx context.Context, orderID int64) error
	MarkFreeTransitUsed(ctx context.Context, userID int64) error
	SavePayment(ctx context.Context, orderID, userID int64, chargeID string, stars int) error
	OrderUser(ctx context.Context, orderID int64) (userID int64, productCode string, err error)
	// RewardReferral засчитывает первый заказ приглашённого и возвращает
	// Telegram ID пригласившего вместе с признаком выданной награды.
	RewardReferral(ctx context.Context, inviteeUserID int64) (inviterTgID int64, granted bool, err error)
	// UseCredit тратит бесплатный товар — награду за приглашения или
	// промокод, — если он у человека есть.
	UseCredit(ctx context.Context, userID int64, productCode string) (bool, error)
	// Credits показывает накопленные бесплатные товары по кодам.
	Credits(ctx context.Context, userID int64) (map[string]int, error)
}

// OrderFlow ведёт человека от кнопки до оплаченного заказа.
//
// Незавершённый выбор держится в памяти: это персональный бот, потеря
// состояния при рестарте безобидна, а всё оплаченное живёт в БД.
type OrderFlow struct {
	mu sync.Mutex
	// awaitingQuestion — товар ждёт текст вопроса от пользователя.
	awaitingQuestion map[int64]string
	// pending — товар, выбранный до того, как появились данные рождения.
	pending map[int64]string

	store  OrderStore
	ui     OrderUI
	sender Sender
}

func NewOrderFlow(store OrderStore, ui OrderUI, sender Sender) *OrderFlow {
	return &OrderFlow{
		awaitingQuestion: map[int64]string{},
		pending:          map[int64]string{},
		store:            store, ui: ui, sender: sender,
	}
}

// CatalogScreen — экран разборов. Отдаётся наружу, чтобы меню могло
// перерисовать им своё сообщение, а не слать новое. Цена зависит от человека:
// товар, открытый промокодом или приглашениями, подписан как бесплатный.
func (f *OrderFlow) CatalogScreen(ctx context.Context, b Buyer) (Screen, error) {
	userID, err := f.store.EnsureUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		return Screen{}, err
	}
	credits, err := f.store.Credits(ctx, userID)
	if err != nil {
		return Screen{}, err
	}

	rows := make([][]MenuButton, 0, len(orders.Catalog)+1)
	for _, p := range orders.Catalog {
		label := p.Title
		switch {
		case p.IsFree():
			label += " — бесплатно"
		case credits[p.Code] > 0:
			label += " — бесплатно 🎟"
		default:
			label += fmt.Sprintf(" — %d ⭐", p.PriceStars)
		}
		rows = append(rows, []MenuButton{{Text: label, Data: callbackPrefix + p.Code}})
	}
	rows = append(rows, backRow(screenMain))

	return Screen{
		Text: "🔮 <b>Персональные разборы</b>\n\n" +
			"Всё считается по твоей карте рождения — реальные положения планет, " +
			"а не общие слова. Выбери, что нужно.",
		Rows: rows,
	}, nil
}

// ShowMenu показывает каталог товаров новым сообщением.
func (f *OrderFlow) ShowMenu(ctx context.Context, b Buyer) error {
	s, err := f.CatalogScreen(ctx, b)
	if err != nil {
		return err
	}
	_, err = f.ui.SendScreen(ctx, b.ChatID, s)
	return err
}

// Select обрабатывает нажатие кнопки товара.
func (f *OrderFlow) Select(ctx context.Context, b Buyer, code string) error {
	product, ok := orders.ByCode(code)
	if !ok {
		return f.reply(ctx, b, "Этот товар сейчас недоступен.")
	}

	userID, err := f.store.EnsureUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		return err
	}

	charts, err := f.store.LatestCharts(ctx, userID, 2)
	if err != nil {
		return err
	}

	if len(charts) == 0 {
		f.remember(b.TelegramID, code)
		return f.ask(ctx, b,
			"Сначала нужна твоя карта рождения — это одна минута.\n"+
				"Заполни данные, и я вернусь к «"+product.Title+"».",
			birthButton("✍️ Ввести данные"))
	}
	if product.RequiresPartner && len(charts) < 2 {
		f.remember(b.TelegramID, code)
		return f.ask(ctx, b,
			"Для совместимости нужны данные второго человека — "+
				"его дата, время и место рождения.",
			birthButton("✍️ Ввести данные партнёра"))
	}

	if product.NeedsQuestion {
		f.awaitQuestion(b.TelegramID, code)
		return f.reply(ctx, b,
			"Напиши свой вопрос одним сообщением — и я соберу разбор именно по нему.")
	}

	return f.start(ctx, b, userID, product, charts, "")
}

// Question принимает текст вопроса, если товар его ждал.
// Возвращает false, если пользователь ничего не заказывал.
func (f *OrderFlow) Question(ctx context.Context, b Buyer, text string) (bool, error) {
	f.mu.Lock()
	code, waiting := f.awaitingQuestion[b.TelegramID]
	if waiting {
		delete(f.awaitingQuestion, b.TelegramID)
	}
	f.mu.Unlock()

	if !waiting {
		return false, nil
	}

	product, ok := orders.ByCode(code)
	if !ok {
		return true, f.reply(ctx, b, "Этот товар сейчас недоступен.")
	}
	if len([]rune(strings.TrimSpace(text))) < 5 {
		f.awaitQuestion(b.TelegramID, code)
		return true, f.reply(ctx, b, "Слишком коротко. Сформулируй вопрос одним предложением.")
	}

	userID, err := f.store.EnsureUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		return true, err
	}
	charts, err := f.store.LatestCharts(ctx, userID, 2)
	if err != nil {
		return true, err
	}
	if len(charts) == 0 {
		f.remember(b.TelegramID, code)
		return true, f.ask(ctx, b,
			"Без карты рождения разбора не будет — заполни данные, это одна минута.",
			birthButton("✍️ Ввести данные"))
	}

	return true, f.start(ctx, b, userID, product, charts, strings.TrimSpace(text))
}

// Resume возвращает человека к товару, выбранному до ввода данных рождения.
func (f *OrderFlow) Resume(ctx context.Context, b Buyer) error {
	f.mu.Lock()
	code, ok := f.pending[b.TelegramID]
	if ok {
		delete(f.pending, b.TelegramID)
	}
	f.mu.Unlock()

	if !ok {
		return nil
	}
	return f.Select(ctx, b, code)
}

// start создаёт заказ: бесплатный сразу в очередь, платный ждёт оплаты.
func (f *OrderFlow) start(ctx context.Context, b Buyer, userID int64,
	p orders.Product, charts []int64, payload string,
) error {
	chartID := charts[0]
	var partnerID *int64
	if p.RequiresPartner {
		partner := charts[1]
		partnerID = &partner
	}

	if p.IsFree() {
		used, err := f.store.FreeTransitUsed(ctx, userID)
		if err != nil {
			return err
		}
		if used {
			return f.ask(ctx, b,
				"Бесплатный прогноз у тебя уже был. Остальное — в каталоге разборов.",
				MenuButton{Text: "🔮 Разборы", Data: navPrefix + screenCatalog})
		}

		if _, err := f.store.CreateOrder(ctx, userID, p.Code, "paid",
			&chartID, partnerID, payload); err != nil {
			return err
		}
		if err := f.store.MarkFreeTransitUsed(ctx, userID); err != nil {
			return err
		}
		f.rewardInviter(ctx, userID)
		return f.reply(ctx, b, waitingMessage(p))
	}

	// Товар, открытый промокодом или приглашениями, уходит в очередь без счёта.
	free, err := f.store.UseCredit(ctx, userID, p.Code)
	if err != nil {
		return err
	}
	if free {
		if _, err := f.store.CreateOrder(ctx, userID, p.Code, "paid",
			&chartID, partnerID, payload); err != nil {
			return err
		}
		f.rewardInviter(ctx, userID)
		return f.reply(ctx, b, "🎟 Этот разбор у тебя бесплатный.\n"+waitingMessage(p))
	}

	orderID, err := f.store.CreateOrder(ctx, userID, p.Code, "new", &chartID, partnerID, payload)
	if err != nil {
		return err
	}
	return f.ui.SendInvoice(ctx, b.ChatID, p.Title, p.Description,
		invoicePayload(orderID), p.PriceStars)
}

// PreCheckout подтверждает счёт: заказ должен существовать.
func (f *OrderFlow) PreCheckout(ctx context.Context, queryID, payload string) error {
	orderID, ok := parseInvoicePayload(payload)
	if !ok {
		return f.ui.AnswerPreCheckout(ctx, queryID, false, "Счёт устарел, открой меню заново.")
	}
	if _, _, err := f.store.OrderUser(ctx, orderID); err != nil {
		return f.ui.AnswerPreCheckout(ctx, queryID, false, "Заказ не найден, открой меню заново.")
	}
	return f.ui.AnswerPreCheckout(ctx, queryID, true, "")
}

// Paid обрабатывает successful_payment: платёж записан, заказ — в очередь.
func (f *OrderFlow) Paid(ctx context.Context, b Buyer, payload, chargeID string, stars int) error {
	orderID, ok := parseInvoicePayload(payload)
	if !ok {
		return fmt.Errorf("bot: unexpected invoice payload %q", payload)
	}

	userID, code, err := f.store.OrderUser(ctx, orderID)
	if err != nil {
		return err
	}
	if err := f.store.SavePayment(ctx, orderID, userID, chargeID, stars); err != nil {
		return err
	}
	if err := f.store.MarkOrderPaid(ctx, orderID); err != nil {
		return err
	}
	f.rewardInviter(ctx, userID)

	product, _ := orders.ByCode(code)
	return f.reply(ctx, b, waitingMessage(product))
}

// rewardInviter засчитывает пригласившему заказ приглашённого. Награда —
// приятный бонус, а не часть покупки: её сбой не должен ронять заказ.
func (f *OrderFlow) rewardInviter(ctx context.Context, userID int64) {
	inviterTgID, granted, err := f.store.RewardReferral(ctx, userID)
	if err != nil {
		slog.Error("referral reward failed", "user_id", userID, "err", err)
		return
	}
	if inviterTgID == 0 {
		return
	}

	text := "Твой приглашённый сделал первый разбор. Ещё немного — и натальная карта за счёт заведения."
	if granted {
		text = "Трое приглашённых дошли до разбора — натальная карта теперь бесплатна. Забирай в каталоге."
	}
	if _, err := f.sender.SendHTML(ctx, strconv.FormatInt(inviterTgID, 10), text); err != nil {
		slog.Error("referral notice not delivered", "tg_id", inviterTgID, "err", err)
	}
}

func waitingMessage(p orders.Product) string {
	text := "Считаю карту… Это займёт пару минут — пришлю сюда, как будет готово."
	if p.DeliversPDF {
		text += "\nПришлю разбор сообщением и PDF-файлом."
	}
	return text
}

func (f *OrderFlow) remember(tgID int64, code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending[tgID] = code
}

func (f *OrderFlow) awaitQuestion(tgID int64, code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.awaitingQuestion[tgID] = code
}

func (f *OrderFlow) reply(ctx context.Context, b Buyer, text string) error {
	_, err := f.sender.SendHTML(ctx, strconv.FormatInt(b.ChatID, 10), text)
	return err
}

// ask отвечает текстом и кнопкой, которая ведёт дальше: тупик, из которого
// человек должен сам вспомнить команду, — худшее место в боте.
func (f *OrderFlow) ask(ctx context.Context, b Buyer, text string, button MenuButton) error {
	_, err := f.ui.SendScreen(ctx, b.ChatID, Screen{
		Text: text,
		Rows: [][]MenuButton{{button}, {{Text: "🏠 В меню", Data: navPrefix + screenMain}}},
	})
	return err
}

// birthButton — кнопка входа в диалог о данных рождения.
func birthButton(label string) MenuButton {
	return MenuButton{Text: label, Data: navPrefix + screenBirthNew}
}
