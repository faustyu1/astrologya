package admin

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/faustyu/astrologya/internal/bot"
	"github.com/faustyu/astrologya/internal/orders"
	"github.com/faustyu/astrologya/internal/store"
)

// paymentsPerPage — сколько платежей помещается на экран, чтобы список
// оставался списком, а не простынёй.
const paymentsPerPage = 8

// paymentScreen — раздел транзакций: список, карточка платежа и возврат.
func (a *Admin) paymentScreen(ctx context.Context, args []string) bot.Screen {
	if len(args) == 0 {
		return a.paymentList(ctx, 0, "")
	}

	switch args[0] {
	case "one":
		if id, ok := parseID(args, 1); ok {
			return a.paymentCard(ctx, id, "")
		}
	case "ask":
		if id, ok := parseID(args, 1); ok {
			return a.refundConfirm(ctx, id)
		}
	case "do":
		if id, ok := parseID(args, 1); ok {
			return a.refund(ctx, id)
		}
	case "ban":
		if id, ok := parseID(args, 1); ok {
			return a.banBuyer(ctx, id)
		}
	default:
		if offset, err := strconv.Atoi(args[0]); err == nil {
			return a.paymentList(ctx, offset, "")
		}
	}
	return a.paymentList(ctx, 0, "")
}

func (a *Admin) paymentList(ctx context.Context, offset int, notice string) bot.Screen {
	if offset < 0 {
		offset = 0
	}

	payments, err := a.repo.RecentPayments(ctx, paymentsPerPage, offset)
	if err != nil {
		return bot.Screen{
			Text: "Транзакции не прочитались: " + html.EscapeString(err.Error()),
			Rows: [][]bot.MenuButton{backRow(sectionMain)},
		}
	}
	total, err := a.repo.CountPayments(ctx)
	if err != nil {
		slog.Warn("payment count failed", "err", err)
	}

	var b strings.Builder
	if notice != "" {
		b.WriteString(notice + "\n\n")
	}
	b.WriteString("💫 <b>Транзакции</b>\n\n")
	if len(payments) == 0 {
		b.WriteString("Платежей нет.")
	} else {
		fmt.Fprintf(&b, "Всего платежей: <b>%d</b>. Нажми на строку, "+
			"чтобы открыть карточку и вернуть звёзды.", total)
	}

	rows := make([][]bot.MenuButton, 0, len(payments)+2)
	for _, p := range payments {
		rows = append(rows, []bot.MenuButton{{
			Text: paymentLabel(p, a.tz),
			Data: fmt.Sprintf("%s%s:one:%d", admPrefix, sectionPay, p.ID),
		}})
	}

	var nav []bot.MenuButton
	if offset > 0 {
		nav = append(nav, bot.MenuButton{
			Text: "←",
			Data: fmt.Sprintf("%s%s:%d", admPrefix, sectionPay, offset-paymentsPerPage),
		})
	}
	if offset+paymentsPerPage < total {
		nav = append(nav, bot.MenuButton{
			Text: "→",
			Data: fmt.Sprintf("%s%s:%d", admPrefix, sectionPay, offset+paymentsPerPage),
		})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows, backRow(sectionMain))
	return bot.Screen{Text: b.String(), Rows: rows}
}

func (a *Admin) paymentCard(ctx context.Context, id int64, notice string) bot.Screen {
	p, err := a.repo.GetPaymentByID(ctx, id)
	if err != nil {
		return a.paymentList(ctx, 0, "Платёж не найден.")
	}

	var b strings.Builder
	if notice != "" {
		b.WriteString(notice + "\n\n")
	}
	fmt.Fprintf(&b, "💫 <b>Платёж #%d</b>\n\n", p.ID)
	fmt.Fprintf(&b, "Товар: <b>%s</b>\n", html.EscapeString(productTitle(p.ProductCode)))
	fmt.Fprintf(&b, "Сумма: <b>%d ⭐</b>\n", p.Stars)
	fmt.Fprintf(&b, "Покупатель: %s (<code>%d</code>)\n",
		html.EscapeString(nameOf(p.Username, p.FirstName)), p.TelegramID)
	fmt.Fprintf(&b, "Когда: %s\n", p.PaidAt.In(a.tz).Format("02.01.2006 15:04"))

	rows := [][]bot.MenuButton{}
	if p.Refunded() {
		who := "по просьбе покупателя"
		if p.RefundedBy == store.RefundByAdmin {
			who = "из админки"
		}
		fmt.Fprintf(&b, "\n↩️ Звёзды возвращены (%s).", who)
	} else {
		rows = append(rows, []bot.MenuButton{{
			Text: fmt.Sprintf("💸 Вернуть %d ⭐", p.Stars),
			Data: fmt.Sprintf("%s%s:ask:%d", admPrefix, sectionPay, p.ID),
		}})
	}
	rows = append(rows,
		[]bot.MenuButton{{
			Text: "🚫 Забанить покупателя",
			Data: fmt.Sprintf("%s%s:ban:%d", admPrefix, sectionPay, p.ID),
		}},
		backRow(sectionPay))
	return bot.Screen{Text: b.String(), Rows: rows}
}

// refundConfirm спрашивает ещё раз: возврат звёзд необратим.
func (a *Admin) refundConfirm(ctx context.Context, id int64) bot.Screen {
	p, err := a.repo.GetPaymentByID(ctx, id)
	if err != nil {
		return a.paymentList(ctx, 0, "Платёж не найден.")
	}

	return bot.Screen{
		Text: fmt.Sprintf("Вернуть <b>%d ⭐</b> покупателю %s за «%s»?\n\n"+
			"Отменить возврат нельзя. Доступ к боту при этом останется — "+
			"забанить можно отдельной кнопкой.",
			p.Stars, html.EscapeString(nameOf(p.Username, p.FirstName)),
			html.EscapeString(productTitle(p.ProductCode))),
		Rows: [][]bot.MenuButton{
			{{Text: "💸 Да, вернуть", Data: fmt.Sprintf("%s%s:do:%d", admPrefix, sectionPay, id)}},
			{{Text: "← Отмена", Data: fmt.Sprintf("%s%s:one:%d", admPrefix, sectionPay, id)}},
		},
	}
}

// refund возвращает звёзды. Платёж помечается до обращения к Bot API:
// служебное сообщение о возврате прилетает боту и должно застать пометку на
// месте, иначе покупатель окажется забанен за наш собственный возврат.
// Отказ API возвращает пометку назад — деньги-то остались у нас.
func (a *Admin) refund(ctx context.Context, id int64) bot.Screen {
	if a.refunder == nil {
		return a.paymentCard(ctx, id, "Возврат недоступен: Bot API не подключён.")
	}

	p, err := a.repo.MarkPaymentRefunded(ctx, id, store.RefundByAdmin)
	if errors.Is(err, store.ErrAlreadyRefunded) {
		return a.paymentCard(ctx, id, "Возврат по этому платежу уже прошёл.")
	}
	if err != nil {
		return a.paymentCard(ctx, id, "Не смог пометить возврат: "+html.EscapeString(err.Error()))
	}

	if err := a.refunder.RefundStars(ctx, p.TelegramID, p.ChargeID); err != nil {
		slog.Error("star refund failed", "payment_id", id, "err", err)
		if restoreErr := a.repo.RestorePayment(ctx, id); restoreErr != nil {
			slog.Error("payment restore failed", "payment_id", id, "err", restoreErr)
		}
		return a.paymentCard(ctx, id, "Telegram отказал в возврате: "+
			html.EscapeString(err.Error()))
	}

	slog.Info("stars refunded", "payment_id", id, "tg_id", p.TelegramID, "stars", p.Stars)
	return a.paymentCard(ctx, id, fmt.Sprintf("✅ Вернул %d ⭐.", p.Stars))
}

func (a *Admin) banBuyer(ctx context.Context, id int64) bot.Screen {
	p, err := a.repo.GetPaymentByID(ctx, id)
	if err != nil {
		return a.paymentList(ctx, 0, "Платёж не найден.")
	}
	if err := a.repo.BanUser(ctx, p.TelegramID, "manual"); err != nil {
		return a.paymentCard(ctx, id, "Не смог забанить: "+html.EscapeString(err.Error()))
	}
	return a.paymentCard(ctx, id, "🚫 Покупатель забанен.")
}

func parseID(args []string, i int) (int64, bool) {
	if len(args) <= i {
		return 0, false
	}
	id, err := strconv.ParseInt(args[i], 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

func paymentLabel(p store.PaymentInfo, tz *time.Location) string {
	mark := "💫"
	if p.Refunded() {
		mark = "↩️"
	}
	return fmt.Sprintf("%s %d⭐ %s · %s · %s", mark, p.Stars,
		productTitle(p.ProductCode), nameOf(p.Username, p.FirstName),
		p.PaidAt.In(tz).Format("02.01"))
}

func productTitle(code string) string {
	if p, ok := orders.ByCode(code); ok {
		return p.Title
	}
	return code
}
