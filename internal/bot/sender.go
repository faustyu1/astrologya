package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"

	"github.com/faustyu/astrologya/internal/render"
)

// Sender доставляет сообщение в чат.
type Sender interface {
	SendHTML(ctx context.Context, chatID, text string) (int, error)
	SendPhoto(ctx context.Context, chatID, caption, photoURL string) (int, error)
}

// LinkButton — URL-кнопка под постом канала.
type LinkButton struct {
	Text string
	URL  string
}

// PostSender публикует пост канала: текстом или фотографией, с кнопками под
// ним. Отдельно от Sender, потому что кнопки нужны только каналу — в личке
// бот отвечает своим меню.
type PostSender interface {
	SendPost(ctx context.Context, chatID, text, photoURL string, buttons []LinkButton) (int, error)
}

// premiumGuard гасит premium-эмодзи, когда Telegram их отклоняет. Ботам без
// купленного на Fragment юзернейма custom emoji запрещены, и тогда отказом
// отвечает каждое сообщение с ними: премиум выключается на весь процесс, а
// сообщение уходит повторно обычными символами.
type premiumGuard struct {
	emoji  *render.EmojiRenderer
	notify func(string)
}

// retry отправляет текст и, если premium-эмодзи отклонены, повторяет попытку
// без них. Пересобирать сообщение не нужно: текст без тегов совпадает с тем,
// что дал бы рендер с выключенным премиумом.
func (g premiumGuard) retry(text string, send func(string) (int, error)) (int, error) {
	id, err := send(text)
	if err == nil || g.emoji == nil || !g.emoji.Enabled() || !badRequest(err) {
		return id, err
	}
	stripped := render.StripPremium(text)
	if stripped == text {
		return id, err
	}

	slog.Warn("send failed with premium emoji; disabling them", "err", err)
	g.emoji.Disable()
	if g.notify != nil {
		g.notify("Premium-эмодзи отклонены Telegram, переключился на обычные.")
	}
	return send(stripped)
}

// TelegramSender — боевая реализация Sender и PostSender поверх telego.
type TelegramSender struct {
	premiumGuard
	bot *telego.Bot
}

func NewTelegramSender(b *telego.Bot) *TelegramSender { return &TelegramSender{bot: b} }

// WithPremium включает автооткат premium-эмодзи.
func (s *TelegramSender) WithPremium(e *render.EmojiRenderer, notify func(string)) *TelegramSender {
	s.premiumGuard = premiumGuard{emoji: e, notify: notify}
	return s
}

// notModifiedDesc — ответ Telegram на редактирование, ничего не меняющее.
const notModifiedDesc = "message is not modified"

// badRequest отличает отказ Telegram от временного сбоя: гасить премиум на
// весь процесс из-за оборвавшейся сети нельзя.
func badRequest(err error) bool {
	var apiErr *telegoapi.Error
	if !errors.As(err, &apiErr) || apiErr.ErrorCode != 400 {
		return false
	}
	// «Сообщение не изменилось» — тоже 400, но к эмодзи отношения не имеет.
	return !strings.Contains(apiErr.Description, notModifiedDesc)
}

// notModified распознаёт отказ «сообщение не изменилось». Повторное нажатие
// той же кнопки меню ошибка для Telegram, но не для человека.
func notModified(err error) bool {
	var apiErr *telegoapi.Error
	return errors.As(err, &apiErr) && strings.Contains(apiErr.Description, notModifiedDesc)
}

// ResolveChatID различает канал по юзернейму и личный чат по числовому id.
func ResolveChatID(v string) (telego.ChatID, error) {
	if strings.HasPrefix(v, "@") {
		return telego.ChatID{Username: v}, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return telego.ChatID{}, fmt.Errorf("bot: chat id %q is neither @username nor a number", v)
	}
	return telego.ChatID{ID: id}, nil
}

func (s *TelegramSender) SendHTML(ctx context.Context, chatID, text string) (int, error) {
	target, err := ResolveChatID(chatID)
	if err != nil {
		return 0, err
	}

	return s.retry(text, func(body string) (int, error) {
		msg, err := s.bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:             target,
			Text:               body,
			ParseMode:          telego.ModeHTML,
			LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
		})
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	})
}

// SendPhoto отправляет фото с HTML-подписью по URL.
func (s *TelegramSender) SendPhoto(ctx context.Context, chatID, caption, photoURL string) (int, error) {
	return s.SendPost(ctx, chatID, caption, photoURL, nil)
}

// SendPost публикует пост канала. Пустой photoURL означает текстовый пост.
func (s *TelegramSender) SendPost(ctx context.Context, chatID, text, photoURL string,
	buttons []LinkButton,
) (int, error) {
	target, err := ResolveChatID(chatID)
	if err != nil {
		return 0, err
	}
	markup := linkMarkup(buttons)

	return s.retry(text, func(body string) (int, error) {
		var msg *telego.Message
		var err error

		if photoURL != "" {
			params := &telego.SendPhotoParams{
				ChatID:    target,
				Photo:     telego.InputFile{URL: photoURL},
				Caption:   body,
				ParseMode: telego.ModeHTML,
			}
			// Присваиваем только непустую разметку: типизированный nil в поле
			// интерфейса уехал бы в API как "null".
			if markup != nil {
				params.ReplyMarkup = markup
			}
			msg, err = s.bot.SendPhoto(ctx, params)
		} else {
			params := &telego.SendMessageParams{
				ChatID:             target,
				Text:               body,
				ParseMode:          telego.ModeHTML,
				LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
			}
			if markup != nil {
				params.ReplyMarkup = markup
			}
			msg, err = s.bot.SendMessage(ctx, params)
		}
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	})
}

// linkMarkup собирает клавиатуру из URL-кнопок: по одной на строку.
func linkMarkup(buttons []LinkButton) *telego.InlineKeyboardMarkup {
	if len(buttons) == 0 {
		return nil
	}
	rows := make([][]telego.InlineKeyboardButton, 0, len(buttons))
	for _, b := range buttons {
		rows = append(rows, []telego.InlineKeyboardButton{{Text: b.Text, URL: b.URL}})
	}
	return &telego.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// SendDocument отправляет файл из памяти с HTML-подписью: PDF собирается
// на лету и на диск не кладётся.
func (s *TelegramSender) SendDocument(ctx context.Context, chatID, caption, filename string, data []byte) (int, error) {
	target, err := ResolveChatID(chatID)
	if err != nil {
		return 0, err
	}

	return s.retry(caption, func(body string) (int, error) {
		msg, err := s.bot.SendDocument(ctx, &telego.SendDocumentParams{
			ChatID:    target,
			Document:  telego.InputFile{File: namedReader{Reader: bytes.NewReader(data), name: filename}},
			Caption:   body,
			ParseMode: telego.ModeHTML,
		})
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	})
}

// namedReader даёт telego имя файла для документа, собранного в памяти.
type namedReader struct {
	*bytes.Reader
	name string
}

func (n namedReader) Name() string { return n.name }
