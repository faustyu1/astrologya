// Package admin — команды владельца бота: статистика, здоровье, посты,
// баны и рассылка. Доступ строго по одному Telegram ID.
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
	"github.com/faustyu/astrologya/internal/store"
)

// Repo — данные, которые нужны админке.
type Repo interface {
	Stats(ctx context.Context, day time.Time) (store.Stats, error)
	RecentJobs(ctx context.Context, limit int) ([]store.Job, error)
	AllTelegramIDs(ctx context.Context) ([]int64, error)
	BanUser(ctx context.Context, tgID int64, reason string) error
	UnbanUser(ctx context.Context, tgID int64) error
	BannedUsers(ctx context.Context, limit int) ([]store.User, error)

	// Транзакции и возвраты.
	RecentPayments(ctx context.Context, limit, offset int) ([]store.PaymentInfo, error)
	CountPayments(ctx context.Context) (int, error)
	GetPaymentByID(ctx context.Context, id int64) (store.PaymentInfo, error)
	MarkPaymentRefunded(ctx context.Context, id int64, by string) (store.PaymentInfo, error)
	RestorePayment(ctx context.Context, id int64) error

	// Промокоды.
	CreatePromo(ctx context.Context, code, productCode string, maxUses int) (store.Promo, error)
	ListPromos(ctx context.Context, limit int) ([]store.Promo, error)
	GetPromo(ctx context.Context, code string) (store.Promo, error)
	SetPromoActive(ctx context.Context, code string, active bool) error
}

// UI — экраны админки. Реализуется тем же bot.TelegoUI, что рисует меню
// пользователю: кнопки у владельца и у покупателя устроены одинаково.
type UI interface {
	SendScreen(ctx context.Context, chatID int64, s bot.Screen) (int, error)
	EditScreen(ctx context.Context, chatID int64, messageID int, s bot.Screen) error
}

// Refunder возвращает звёзды через Bot API.
type Refunder interface {
	RefundStars(ctx context.Context, tgID int64, chargeID string) error
}

// Posts — работа с постами канала.
type Posts interface {
	Preview(ctx context.Context, kind string, date time.Time) (string, error)
	Regen(ctx context.Context, kind string, date time.Time) error
}

// Sender отправляет ответы админу и сообщения рассылки.
type Sender interface {
	SendHTML(ctx context.Context, chatID, text string) (int, error)
}

// Subscribers — счётчик подписчиков канала.
type Subscribers interface {
	Count(ctx context.Context, channel string) (int, error)
}

// jobsInHealth — сколько последних джоб показывать в /health.
const jobsInHealth = 10

// broadcastPause — Telegram не любит очередь сообщений без пауз.
const broadcastPause = 50 * time.Millisecond

type Admin struct {
	id       int64
	channel  string
	repo     Repo
	posts    Posts
	sender   Sender
	subs     Subscribers
	llmLimit int
	tz       *time.Location
	now      func() time.Time
	pause    time.Duration

	// Кнопочная часть. Без неё админка остаётся текстовой: экраны просто
	// некуда рисовать.
	ui       UI
	refunder Refunder
	botUser  string

	// Шаги, где кнопкой не обойтись, ждут следующего сообщения владельца.
	// Апдейты разбираются по одному, поэтому синхронизация не нужна.
	awaiting string
	draft    string

	// /nasa: проверка картинки дня. Без неё команда отвечает, что не подключено.
	apod   APODSource
	photos PhotoSender
}

func New(adminID int64, channel string, repo Repo, posts Posts, sender Sender,
	subs Subscribers, llmLimit int, tz *time.Location,
) *Admin {
	return &Admin{
		id: adminID, channel: channel, repo: repo, posts: posts, sender: sender,
		subs: subs, llmLimit: llmLimit, tz: tz, now: time.Now, pause: broadcastPause,
	}
}

// WithScreens включает кнопочную админку: экраны, ссылки на промокоды и
// возврат звёзд. Текстовые команды продолжают работать и без неё.
func (a *Admin) WithScreens(ui UI, refunder Refunder, botUsername string) *Admin {
	a.ui, a.refunder, a.botUser = ui, refunder, botUsername
	return a
}

// Handle разбирает админскую команду. Возвращает false, если сообщение не
// админское: чужой Telegram ID не должен даже узнать, что команды есть.
func (a *Admin) Handle(ctx context.Context, tgID, chatID int64, text string) bool {
	if a.id == 0 || tgID != a.id {
		return false
	}

	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	name, _, _ := strings.Cut(fields[0], "@")
	args := fields[1:]

	// Шаг экрана, который ждёт текст, важнее команд — кроме самих команд:
	// набранная команда должна прерывать ожидание, а не улетать в рассылку.
	if a.awaiting != "" && !strings.HasPrefix(name, "/") {
		a.acceptInput(ctx, chatID, text)
		return true
	}

	switch name {
	case "/stats":
		a.reply(ctx, chatID, a.stats(ctx))
	case "/health":
		a.reply(ctx, chatID, a.health(ctx))
	case "/preview":
		a.reply(ctx, chatID, a.preview(ctx, args))
	case "/regen":
		a.reply(ctx, chatID, a.regen(ctx, args))
	case "/ban":
		a.reply(ctx, chatID, a.ban(ctx, args))
	case "/unban":
		a.reply(ctx, chatID, a.unban(ctx, args))
	case "/broadcast":
		a.reply(ctx, chatID, a.broadcast(ctx, text))
	case "/nasa":
		a.nasa(ctx, chatID)
	case "/admin":
		a.openMain(ctx, chatID)
	default:
		return false
	}
	return true
}

// openMain показывает главный экран админки, а без кнопок — старую справку.
func (a *Admin) openMain(ctx context.Context, chatID int64) {
	if a.ui == nil {
		a.reply(ctx, chatID, adminHelp)
		return
	}
	if _, err := a.ui.SendScreen(ctx, chatID, a.mainScreen(ctx)); err != nil {
		slog.Error("admin screen failed", "err", err)
	}
}

const adminHelp = "<b>Команды</b>\n" +
	"/stats — цифры\n" +
	"/health — джобы, очередь, лимиты\n" +
	"/preview daily|sky|evening [ДД.ММ.ГГГГ]\n" +
	"/regen daily|sky|evening [ДД.ММ.ГГГГ]\n" +
	"/ban &lt;tg_id&gt; [причина]\n" +
	"/unban &lt;tg_id&gt;\n" +
	"/broadcast &lt;текст&gt;\n" +
	"/nasa — картинка дня NASA за сегодня"

func (a *Admin) stats(ctx context.Context) string {
	day := a.now().In(a.tz).Truncate(24 * time.Hour)

	st, err := a.repo.Stats(ctx, day)
	if err != nil {
		return "Не смог собрать статистику: " + err.Error()
	}

	var b strings.Builder
	b.WriteString("📊 <b>Статистика</b>\n\n")

	if a.subs != nil {
		if n, err := a.subs.Count(ctx, a.channel); err == nil {
			fmt.Fprintf(&b, "Подписчиков канала: <b>%d</b>\n", n)
		} else {
			slog.Warn("channel member count failed", "err", err)
		}
	}

	fmt.Fprintf(&b, "Пользователей бота: <b>%d</b> (забанено %d)\n", st.Users, st.BannedUsers)
	fmt.Fprintf(&b, "Карт рождения: <b>%d</b>\n\n", st.Charts)

	fmt.Fprintf(&b, "Заказов: <b>%d</b> — доставлено %d, в очереди %d, упало %d\n",
		st.Orders, st.DeliveredOrders, st.PendingOrders, st.FailedOrders)
	fmt.Fprintf(&b, "Звёзд получено: <b>%d</b>", st.StarsEarned)
	if st.StarsRefunded > 0 {
		fmt.Fprintf(&b, " (возвращено %d)", st.StarsRefunded)
	}
	fmt.Fprintf(&b, "\nАктивных подписок: <b>%d</b>\n\n", st.ActiveSubs)

	// Честная метрика вместо «просмотр → заказ»: показов поста Bot API не
	// отдаёт, поэтому считаем от пользователей бота.
	if st.Users > 0 {
		fmt.Fprintf(&b, "Заказов на пользователя: <b>%.2f</b>\n", float64(st.Orders)/float64(st.Users))
	}
	fmt.Fprintf(&b, "Запросов к модели за сутки: <b>%d</b>/%d (ошибок %d)\n",
		st.LLMRequestsToday, a.llmLimit, st.LLMFailedToday)
	fmt.Fprintf(&b, "Постов сегодня: <b>%d</b>", st.PostsToday)
	return b.String()
}

func (a *Admin) health(ctx context.Context) string {
	var b strings.Builder
	b.WriteString("🩺 <b>Здоровье</b>\n\n")

	st, err := a.repo.Stats(ctx, a.now().In(a.tz).Truncate(24*time.Hour))
	if err == nil {
		fmt.Fprintf(&b, "Очередь заказов: <b>%d</b> ждут, %d упали\n",
			st.PendingOrders, st.FailedOrders)
		fmt.Fprintf(&b, "Квота модели: <b>%d</b>/%d\n\n", st.LLMRequestsToday, a.llmLimit)
	}

	jobs, err := a.repo.RecentJobs(ctx, jobsInHealth)
	if err != nil {
		return b.String() + "Джобы прочитать не смог: " + err.Error()
	}
	if len(jobs) == 0 {
		return b.String() + "Джоб пока не было."
	}

	b.WriteString("<b>Последние джобы</b>\n")
	for _, j := range jobs {
		mark := "✅"
		switch j.Status {
		case "failed":
			mark = "❌"
		case "running":
			mark = "⏳"
		}
		fmt.Fprintf(&b, "%s <code>%s</code> — %s, попыток %d\n",
			mark, html.EscapeString(j.Key), j.Status, j.Attempts)
		if j.LastError != "" {
			fmt.Fprintf(&b, "   %s\n", html.EscapeString(cut(j.LastError, 200)))
		}
	}
	return b.String()
}

func (a *Admin) preview(ctx context.Context, args []string) string {
	kind, day, err := a.parsePost(args)
	if err != nil {
		return err.Error()
	}

	text, err := a.posts.Preview(ctx, kind, day)
	if err != nil {
		return "Превью не собралось: " + err.Error()
	}
	return text
}

func (a *Admin) regen(ctx context.Context, args []string) string {
	kind, day, err := a.parsePost(args)
	if err != nil {
		return err.Error()
	}

	if err := a.posts.Regen(ctx, kind, day); err != nil {
		return "Перевыпуск не удался: " + err.Error()
	}
	return fmt.Sprintf("Пост %s на %s выпущен заново.", kind, day.Format("02.01.2006"))
}

// parsePost разбирает «kind [дата]». Без даты берутся сегодняшние сутки.
func (a *Admin) parsePost(args []string) (string, time.Time, error) {
	if len(args) == 0 {
		return "", time.Time{}, fmt.Errorf("нужен тип поста: daily, sky или evening")
	}

	kind := args[0]
	known := false
	for _, k := range []string{"daily", "sky", "evening"} {
		if k == kind {
			known = true
			break
		}
	}
	if !known {
		return "", time.Time{}, fmt.Errorf("не знаю тип поста %q — есть daily, sky, evening", kind)
	}

	day := a.now().In(a.tz).Truncate(24 * time.Hour)
	if len(args) > 1 {
		parsed, err := time.ParseInLocation("02.01.2006", args[1], a.tz)
		if err != nil {
			return "", time.Time{}, fmt.Errorf("дата не разобрана, нужен формат ДД.ММ.ГГГГ")
		}
		day = parsed
	}
	return kind, day, nil
}

func (a *Admin) ban(ctx context.Context, args []string) string {
	if len(args) == 0 {
		return "Нужен Telegram ID: /ban 123456 [причина]"
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return "Telegram ID должен быть числом."
	}

	reason := "manual"
	if len(args) > 1 {
		reason = strings.Join(args[1:], " ")
	}
	if err := a.repo.BanUser(ctx, id, reason); err != nil {
		return "Не смог забанить: " + err.Error()
	}
	return fmt.Sprintf("Пользователь %d забанен (%s).", id, reason)
}

func (a *Admin) unban(ctx context.Context, args []string) string {
	if len(args) == 0 {
		return "Нужен Telegram ID: /unban 123456"
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return "Telegram ID должен быть числом."
	}
	if err := a.repo.UnbanUser(ctx, id); err != nil {
		return "Не смог разбанить: " + err.Error()
	}
	return fmt.Sprintf("Пользователь %d разбанен.", id)
}

// broadcast рассылает текст всем, кроме забаненных.
func (a *Admin) broadcast(ctx context.Context, raw string) string {
	_, text, _ := strings.Cut(raw, " ")
	text = strings.TrimSpace(text)
	if text == "" {
		return "Нужен текст: /broadcast Привет!"
	}
	return a.broadcastTo(ctx, text)
}

// broadcastTo — сама доставка. Отделена от разбора команды, потому что тот
// же текст приходит и с экрана рассылки, где команды нет.
func (a *Admin) broadcastTo(ctx context.Context, text string) string {
	ids, err := a.repo.AllTelegramIDs(ctx)
	if err != nil {
		return "Не смог получить список получателей: " + err.Error()
	}

	sent, failed := 0, 0
	for _, id := range ids {
		if _, err := a.sender.SendHTML(ctx, strconv.FormatInt(id, 10), text); err != nil {
			slog.Warn("broadcast delivery failed", "tg_id", id, "err", err)
			failed++
		} else {
			sent++
		}
		if a.pause > 0 {
			select {
			case <-time.After(a.pause):
			case <-ctx.Done():
				return fmt.Sprintf("Рассылка прервана: доставлено %d, не доставлено %d.", sent, failed)
			}
		}
	}
	return fmt.Sprintf("Рассылка закончена: доставлено %d, не доставлено %d.", sent, failed)
}

func (a *Admin) reply(ctx context.Context, chatID int64, text string) {
	if _, err := a.sender.SendHTML(ctx, strconv.FormatInt(chatID, 10), text); err != nil {
		slog.Error("admin reply failed", "err", err)
	}
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
