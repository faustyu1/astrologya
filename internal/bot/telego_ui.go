package bot

import (
	"context"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/render"
)

// invoiceTitleLimit — Bot API режет заголовок счёта на 32 символах.
const invoiceTitleLimit = 32

// starsCurrency — оплата идёт только звёздами (спека §7).
const starsCurrency = "XTR"

// TelegoUI — боевая реализация OrderUI и MenuUI поверх telego.
type TelegoUI struct {
	premiumGuard
	bot *telego.Bot
}

func NewTelegoUI(b *telego.Bot) *TelegoUI { return &TelegoUI{bot: b} }

// WithPremium включает автооткат premium-эмодзи в экранах меню.
func (u *TelegoUI) WithPremium(e *render.EmojiRenderer, notify func(string)) *TelegoUI {
	u.premiumGuard = premiumGuard{emoji: e, notify: notify}
	return u
}

// SendScreen показывает экран новым сообщением.
func (u *TelegoUI) SendScreen(ctx context.Context, chatID int64, s Screen) (int, error) {
	return u.retry(s.Text, func(text string) (int, error) {
		msg, err := u.bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:             telego.ChatID{ID: chatID},
			Text:               text,
			ParseMode:          telego.ModeHTML,
			LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
			ReplyMarkup:        screenMarkup(s),
		})
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	})
}

// EditScreen перерисовывает уже отправленное сообщение. Переход по меню не
// плодит новых сообщений — экран меняется на месте.
func (u *TelegoUI) EditScreen(ctx context.Context, chatID int64, messageID int, s Screen) error {
	_, err := u.retry(s.Text, func(text string) (int, error) {
		_, err := u.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:             telego.ChatID{ID: chatID},
			MessageID:          messageID,
			Text:               text,
			ParseMode:          telego.ModeHTML,
			LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
			ReplyMarkup:        screenMarkup(s),
		})
		return messageID, err
	})
	// Повторное нажатие той же кнопки ничего не меняет — для Telegram это
	// ошибка, для человека нет.
	if notModified(err) {
		return nil
	}
	return err
}

// screenMarkup собирает inline-клавиатуру экрана. Кнопка с URL уводит
// наружу, остальные возвращают callback.
func screenMarkup(s Screen) *telego.InlineKeyboardMarkup {
	if len(s.Rows) == 0 {
		return nil
	}
	rows := make([][]telego.InlineKeyboardButton, 0, len(s.Rows))
	for _, row := range s.Rows {
		buttons := make([]telego.InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			buttons = append(buttons, telego.InlineKeyboardButton{
				Text:         b.Text,
				CallbackData: b.Data,
				URL:          b.URL,
			})
		}
		rows = append(rows, buttons)
	}
	return &telego.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// SendInvoice выставляет счёт в звёздах. Для XTR provider_token пустой, а
// в prices ровно одна позиция — это требование Bot API.
func (u *TelegoUI) SendInvoice(ctx context.Context, chatID int64,
	title, description, payload string, stars int,
) error {
	_, err := u.bot.SendInvoice(ctx, &telego.SendInvoiceParams{
		ChatID:      telego.ChatID{ID: chatID},
		Title:       cutRunes(title, invoiceTitleLimit),
		Description: description,
		Payload:     payload,
		Currency:    starsCurrency,
		Prices:      []telego.LabeledPrice{{Label: cutRunes(title, invoiceTitleLimit), Amount: stars}},
	})
	return err
}

func (u *TelegoUI) AnswerPreCheckout(ctx context.Context, queryID string, ok bool, message string) error {
	return u.bot.AnswerPreCheckoutQuery(ctx, &telego.AnswerPreCheckoutQueryParams{
		PreCheckoutQueryID: queryID,
		Ok:                 ok,
		ErrorMessage:       message,
	})
}

// RefundStars возвращает звёзды за платёж. Telegram присылает покупателю
// служебное сообщение о возврате, поэтому отдельно уведомлять его не нужно.
func (u *TelegoUI) RefundStars(ctx context.Context, tgID int64, chargeID string) error {
	return u.bot.RefundStarPayment(ctx, &telego.RefundStarPaymentParams{
		UserID:                  tgID,
		TelegramPaymentChargeID: chargeID,
	})
}

func (u *TelegoUI) AnswerCallback(ctx context.Context, queryID string) error {
	return u.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: queryID,
	})
}

func cutRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}

// MemberCounter считает подписчиков канала для админской статистики.
type MemberCounter struct{ bot *telego.Bot }

func NewMemberCounter(b *telego.Bot) *MemberCounter { return &MemberCounter{bot: b} }

func (m *MemberCounter) Count(ctx context.Context, channel string) (int, error) {
	target, err := ResolveChatID(channel)
	if err != nil {
		return 0, err
	}
	count, err := m.bot.GetChatMemberCount(ctx, &telego.GetChatMemberCountParams{ChatID: target})
	if err != nil {
		return 0, err
	}
	return *count, nil
}
