package admin

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/faustyu/astrologya/internal/bot"
)

// admPrefix помечает кнопки админки. Пользовательские экраны ходят под
// своими префиксами, поэтому перепутать нажатия нельзя.
const admPrefix = "adm:"

// Разделы админки. Значение уезжает в callback_data — держим коротким:
// Bot API отводит на неё 64 байта вместе с аргументами.
const (
	sectionMain    = "main"
	sectionStats   = "stats"
	sectionHealth  = "health"
	sectionPosts   = "posts"
	sectionPromos  = "promos"
	sectionPay     = "pay"
	sectionBans    = "bans"
	sectionCast    = "cast"
	sectionCommand = "cmd"
)

// Чего админка ждёт следующим сообщением.
const (
	awaitBan  = "ban"
	awaitCast = "cast"
)

// bannedOnScreen — сколько закрытых доступов показывать списком.
const bannedOnScreen = 10

// Navigate обрабатывает нажатие админской кнопки. Возвращает false, если
// кнопка не админская или нажал её кто-то другой: чужой Telegram ID не
// должен даже узнать, что эти экраны существуют.
func (a *Admin) Navigate(ctx context.Context, tgID, chatID int64, messageID int, data string) bool {
	if a.id == 0 || tgID != a.id || a.ui == nil {
		return false
	}
	rest, ok := strings.CutPrefix(data, admPrefix)
	if !ok {
		return false
	}

	parts := strings.Split(rest, ":")
	args := parts[1:]

	// Уход на другой экран отменяет ожидание текста: иначе следующее
	// сообщение владельца улетело бы в брошенную рассылку.
	a.awaiting = ""

	var screen bot.Screen
	switch parts[0] {
	case sectionStats:
		screen = a.textScreen(a.stats(ctx), sectionStats)
	case sectionHealth:
		screen = a.textScreen(a.health(ctx), sectionHealth)
	case sectionPosts:
		screen = a.postsScreen(ctx, args)
	case sectionPromos:
		screen = a.promoScreen(ctx, args)
	case sectionPay:
		screen = a.paymentScreen(ctx, args)
	case sectionBans:
		screen = a.bansScreen(ctx, args)
	case sectionCast:
		screen = a.castScreen(ctx, args)
	case sectionCommand:
		screen = bot.Screen{Text: adminHelp, Rows: [][]bot.MenuButton{backRow(sectionMain)}}
	default:
		screen = a.mainScreen(ctx)
	}

	if err := a.ui.EditScreen(ctx, chatID, messageID, screen); err != nil {
		slog.Error("admin screen failed", "data", data, "err", err)
	}
	return true
}

func (a *Admin) mainScreen(ctx context.Context) bot.Screen {
	var b strings.Builder
	b.WriteString("🛠 <b>Админка</b>\n\n")

	day := a.now().In(a.tz).Truncate(24 * time.Hour)
	if st, err := a.repo.Stats(ctx, day); err == nil {
		fmt.Fprintf(&b, "Пользователей <b>%d</b> · заказов <b>%d</b> · звёзд <b>%d</b>\n",
			st.Users, st.Orders, st.StarsEarned)
		if st.PendingOrders > 0 || st.FailedOrders > 0 {
			fmt.Fprintf(&b, "В очереди <b>%d</b>, упало <b>%d</b>\n", st.PendingOrders, st.FailedOrders)
		}
	}

	return bot.Screen{
		Text: b.String(),
		Rows: [][]bot.MenuButton{
			{button("📊 Статистика", sectionStats), button("🩺 Здоровье", sectionHealth)},
			{button("📝 Посты", sectionPosts), button("📣 Рассылка", sectionCast)},
			{button("🎟 Промокоды", sectionPromos), button("💫 Транзакции", sectionPay)},
			{button("🚫 Баны", sectionBans), button("❔ Команды", sectionCommand)},
		},
	}
}

// textScreen — экран-отчёт: длинный текст и кнопки «обновить» и «назад».
func (a *Admin) textScreen(text, self string) bot.Screen {
	return bot.Screen{
		Text: text,
		Rows: [][]bot.MenuButton{{
			{Text: "🔄 Обновить", Data: admPrefix + self},
			{Text: "← Назад", Data: admPrefix + sectionMain},
		}},
	}
}

// postsScreen показывает превью и перевыпуск постов за сегодня. Пост за
// другую дату остаётся за текстовыми командами: кнопкой календарь не собрать.
func (a *Admin) postsScreen(ctx context.Context, args []string) bot.Screen {
	kinds := []struct{ code, title string }{
		{"daily", "🌅 Утренний"},
		{"sky", "🔭 Небо"},
		{"evening", "🌙 Вечерний"},
	}

	text := "📝 <b>Посты за сегодня</b>\n\nПревью ничего не публикует. " +
		"Перевыпуск заменяет пост в канале.\n\nЗа другую дату — " +
		"<code>/preview daily 07.08.2026</code>."

	if len(args) >= 2 {
		day := a.now().In(a.tz).Truncate(24 * time.Hour)
		switch args[0] {
		case "preview":
			out, err := a.posts.Preview(ctx, args[1], day)
			if err != nil {
				text = "Превью не собралось: " + html.EscapeString(err.Error())
			} else {
				text = out
			}
		case "regen":
			if err := a.posts.Regen(ctx, args[1], day); err != nil {
				text = "Перевыпуск не удался: " + html.EscapeString(err.Error())
			} else {
				text = fmt.Sprintf("Пост %s выпущен заново.", args[1])
			}
		}
	}

	rows := make([][]bot.MenuButton, 0, len(kinds)+1)
	for _, k := range kinds {
		rows = append(rows, []bot.MenuButton{
			{Text: k.title + ": превью", Data: admPrefix + sectionPosts + ":preview:" + k.code},
			{Text: "перевыпуск", Data: admPrefix + sectionPosts + ":regen:" + k.code},
		})
	}
	rows = append(rows, backRow(sectionMain))
	return bot.Screen{Text: text, Rows: rows}
}

func (a *Admin) bansScreen(ctx context.Context, args []string) bot.Screen {
	if len(args) >= 2 && args[0] == "unban" {
		if id, err := strconv.ParseInt(args[1], 10, 64); err == nil {
			if err := a.repo.UnbanUser(ctx, id); err != nil {
				slog.Error("unban failed", "tg_id", id, "err", err)
			}
		}
	}
	if len(args) >= 1 && args[0] == "add" {
		a.awaiting = awaitBan
		return bot.Screen{
			Text: "Пришли Telegram ID и, если нужно, причину одним сообщением:\n" +
				"<code>123456789 спам в личке</code>",
			Rows: [][]bot.MenuButton{backRow(sectionBans)},
		}
	}

	users, err := a.repo.BannedUsers(ctx, bannedOnScreen)
	if err != nil {
		return bot.Screen{
			Text: "Список банов не прочитался: " + html.EscapeString(err.Error()),
			Rows: [][]bot.MenuButton{backRow(sectionMain)},
		}
	}

	var b strings.Builder
	b.WriteString("🚫 <b>Закрытый доступ</b>\n\n")
	if len(users) == 0 {
		b.WriteString("Никого не забанено.")
	}

	rows := make([][]bot.MenuButton, 0, len(users)+2)
	for _, u := range users {
		fmt.Fprintf(&b, "<code>%d</code> %s — %s\n", u.TelegramID,
			html.EscapeString(nameOf(u.Username, u.FirstName)), html.EscapeString(u.BanReason))
		rows = append(rows, []bot.MenuButton{{
			Text: fmt.Sprintf("✅ Разбанить %d", u.TelegramID),
			Data: fmt.Sprintf("%s%s:unban:%d", admPrefix, sectionBans, u.TelegramID),
		}})
	}
	rows = append(rows,
		[]bot.MenuButton{{Text: "🚫 Забанить по ID", Data: admPrefix + sectionBans + ":add"}},
		backRow(sectionMain))
	return bot.Screen{Text: b.String(), Rows: rows}
}

// castScreen ведёт рассылку: сначала текст, потом подтверждение. Отправить
// сообщение всем случайным нажатием не должно получаться.
func (a *Admin) castScreen(ctx context.Context, args []string) bot.Screen {
	if len(args) >= 1 && args[0] == "ok" {
		text := a.draft
		a.draft = ""
		if text == "" {
			return bot.Screen{
				Text: "Текст рассылки потерялся — набери заново.",
				Rows: [][]bot.MenuButton{backRow(sectionMain)},
			}
		}
		return bot.Screen{
			Text: a.broadcastTo(ctx, text),
			Rows: [][]bot.MenuButton{backRow(sectionMain)},
		}
	}

	a.awaiting = awaitCast
	a.draft = ""
	return bot.Screen{
		Text: "📣 <b>Рассылка</b>\n\nПришли текст одним сообщением — покажу, " +
			"как он будет выглядеть, и спрошу подтверждение.",
		Rows: [][]bot.MenuButton{backRow(sectionMain)},
	}
}

// acceptInput принимает сообщение на шаге, который его ждал.
func (a *Admin) acceptInput(ctx context.Context, chatID int64, text string) {
	awaiting := a.awaiting
	a.awaiting = ""

	switch awaiting {
	case awaitBan:
		a.reply(ctx, chatID, a.ban(ctx, strings.Fields(text)))
	case awaitCast:
		a.draft = strings.TrimSpace(text)
		if a.ui == nil {
			a.reply(ctx, chatID, a.broadcastTo(ctx, a.draft))
			return
		}
		if _, err := a.ui.SendScreen(ctx, chatID, bot.Screen{
			Text: "Так увидят рассылку:\n\n" + a.draft,
			Rows: [][]bot.MenuButton{{
				{Text: "📣 Отправить всем", Data: admPrefix + sectionCast + ":ok"},
				{Text: "← Отмена", Data: admPrefix + sectionMain},
			}},
		}); err != nil {
			slog.Error("admin screen failed", "err", err)
		}
	}
}

func button(text, section string) bot.MenuButton {
	return bot.MenuButton{Text: text, Data: admPrefix + section}
}

func backRow(section string) []bot.MenuButton {
	return []bot.MenuButton{{Text: "← Назад", Data: admPrefix + section}}
}

// nameOf выбирает, как называть человека в списках.
func nameOf(username, firstName string) string {
	if username != "" {
		return "@" + username
	}
	if firstName != "" {
		return firstName
	}
	return "без имени"
}
