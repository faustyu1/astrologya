package admin

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"time"

	"github.com/faustyu/astrologya/internal/external"
)

// APODSource отдаёт картинку дня NASA.
type APODSource interface {
	ForDate(ctx context.Context, date time.Time) (*external.APOD, error)
}

// PhotoSender отправляет фото по URL.
type PhotoSender interface {
	SendPhoto(ctx context.Context, chatID, caption, photoURL string) (int, error)
}

// WithAPOD включает /nasa — проверку, что картинка дня NASA достаётся.
func (a *Admin) WithAPOD(src APODSource, photos PhotoSender) *Admin {
	a.apod, a.photos = src, photos
	return a
}

// nasa присылает владельцу картинку дня за сегодня так, как её увидит
// sky-пост, а при сбое — текст ошибки, чтобы было видно, что сломалось.
func (a *Admin) nasa(ctx context.Context, chatID int64) {
	if a.apod == nil || a.photos == nil {
		a.reply(ctx, chatID, "APOD не подключён.")
		return
	}
	got, err := a.apod.ForDate(ctx, a.now())
	if err != nil {
		a.reply(ctx, chatID, "NASA APOD не ответил: <code>"+html.EscapeString(err.Error())+"</code>")
		return
	}
	caption := fmt.Sprintf("NASA · %s\n%s · %s", html.EscapeString(got.Title),
		html.EscapeString(got.Date), html.EscapeString(got.MediaType))
	if got.MediaType != "image" {
		a.reply(ctx, chatID, caption+"\nНе картинка, в пост не попадёт: "+html.EscapeString(got.URL))
		return
	}
	if _, err := a.photos.SendPhoto(ctx, strconv.FormatInt(chatID, 10), caption, got.URL); err != nil {
		slog.Error("admin nasa photo failed", "err", err)
		a.reply(ctx, chatID, caption+"\nTelegram не принял фото: <code>"+
			html.EscapeString(err.Error())+"</code>\n"+html.EscapeString(got.URL))
	}
}
