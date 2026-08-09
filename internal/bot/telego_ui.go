package bot

import (
	"context"

	"github.com/mymmrac/telego"
)

// invoiceTitleLimit — Bot API режет заголовок счёта на 32 символах.
const invoiceTitleLimit = 32

// starsCurrency — оплата идёт только звёздами (спека §7).
const starsCurrency = "XTR"

// TelegoUI — боевая реализация OrderUI поверх telego.
type TelegoUI struct{ bot *telego.Bot }

func NewTelegoUI(b *telego.Bot) *TelegoUI { return &TelegoUI{bot: b} }

// SendMenu показывает товары inline-клавиатурой: одна кнопка на строку,
// иначе на телефоне названия не читаются.
func (u *TelegoUI) SendMenu(ctx context.Context, chatID int64, text string, buttons []MenuButton) error {
	rows := make([][]telego.InlineKeyboardButton, 0, len(buttons))
	for _, b := range buttons {
		rows = append(rows, []telego.InlineKeyboardButton{{
			Text:         b.Text,
			CallbackData: b.Data,
		}})
	}

	_, err := u.bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      telego.ChatID{ID: chatID},
		Text:        text,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: rows},
	})
	return err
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
