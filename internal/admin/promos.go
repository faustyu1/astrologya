package admin

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/faustyu/astrologya/internal/bot"
	"github.com/faustyu/astrologya/internal/orders"
	"github.com/faustyu/astrologya/internal/store"
)

// promosOnScreen — сколько кодов показывать списком.
const promosOnScreen = 10

// promoLimits — варианты лимита, вынесенные на кнопки. Ноль — без предела.
var promoLimits = []int{1, 10, 50, 0}

// promoSuffix — длина случайного хвоста кода. Пять знаков из алфавита без
// похожих букв дают миллионы вариантов: подобрать чужой код не выйдет.
const promoSuffix = 5

// promoAlphabet — без 0/O и 1/I: код диктуют голосом и переписывают руками.
const promoAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// promoScreen — раздел промокодов и всё, что с ними делается.
func (a *Admin) promoScreen(ctx context.Context, args []string) bot.Screen {
	if len(args) == 0 {
		return a.promoList(ctx, "")
	}

	switch args[0] {
	case "new":
		return a.promoNew(ctx, args[1:])
	case "one":
		if len(args) > 1 {
			return a.promoCard(ctx, args[1], "")
		}
	case "off", "on":
		if len(args) > 1 {
			active := args[0] == "on"
			if err := a.repo.SetPromoActive(ctx, args[1], active); err != nil {
				return a.promoList(ctx, "Не смог переключить код: "+html.EscapeString(err.Error()))
			}
			return a.promoCard(ctx, args[1], "")
		}
	}
	return a.promoList(ctx, "")
}

func (a *Admin) promoList(ctx context.Context, notice string) bot.Screen {
	promos, err := a.repo.ListPromos(ctx, promosOnScreen)
	if err != nil {
		return bot.Screen{
			Text: "Промокоды не прочитались: " + html.EscapeString(err.Error()),
			Rows: [][]bot.MenuButton{backRow(sectionMain)},
		}
	}

	var b strings.Builder
	if notice != "" {
		b.WriteString(notice + "\n\n")
	}
	b.WriteString("🎟 <b>Промокоды</b>\n\n")
	if len(promos) == 0 {
		b.WriteString("Кодов пока нет. Создай первый — ссылку можно класть " +
			"в пост, сторис или отдавать лично.")
	} else {
		b.WriteString("Ссылка работает как приглашение: человек открывает её, " +
			"код засчитывается, товар становится бесплатным.")
	}

	rows := make([][]bot.MenuButton, 0, len(promos)+2)
	for _, p := range promos {
		rows = append(rows, []bot.MenuButton{{
			Text: promoLabel(p),
			Data: fmt.Sprintf("%s%s:one:%s", admPrefix, sectionPromos, p.Code),
		}})
	}
	rows = append(rows,
		[]bot.MenuButton{{Text: "➕ Создать код", Data: admPrefix + sectionPromos + ":new"}},
		backRow(sectionMain))
	return bot.Screen{Text: b.String(), Rows: rows}
}

// promoNew ведёт создание по шагам: товар, потом лимит. Сам код придумывать
// не нужно — он генерируется и сразу показывается готовой ссылкой.
func (a *Admin) promoNew(ctx context.Context, args []string) bot.Screen {
	if len(args) == 0 {
		rows := make([][]bot.MenuButton, 0, len(orders.Catalog)+1)
		for _, p := range orders.Catalog {
			if p.IsFree() {
				continue // бесплатный товар промокодом не открыть
			}
			rows = append(rows, []bot.MenuButton{{
				Text: fmt.Sprintf("%s — %d ⭐", p.Title, p.PriceStars),
				Data: fmt.Sprintf("%s%s:new:%s", admPrefix, sectionPromos, p.Code),
			}})
		}
		rows = append(rows, backRow(sectionPromos))
		return bot.Screen{
			Text: "🎟 <b>Новый промокод</b>\n\nКакой разбор он открывает?",
			Rows: rows,
		}
	}

	productCode := args[0]
	product, ok := orders.ByCode(productCode)
	if !ok {
		return a.promoList(ctx, "Такого товара нет.")
	}

	if len(args) == 1 {
		rows := make([][]bot.MenuButton, 0, len(promoLimits)+1)
		for _, limit := range promoLimits {
			rows = append(rows, []bot.MenuButton{{
				Text: limitLabel(limit),
				Data: fmt.Sprintf("%s%s:new:%s:%d", admPrefix, sectionPromos, productCode, limit),
			}})
		}
		rows = append(rows, backRow(sectionPromos))
		return bot.Screen{
			Text: fmt.Sprintf("🎟 <b>%s</b>\n\nСколько человек смогут "+
				"воспользоваться кодом?", html.EscapeString(product.Title)),
			Rows: rows,
		}
	}

	maxUses, err := strconv.Atoi(args[1])
	if err != nil || maxUses < 0 {
		return a.promoList(ctx, "Лимит не разобран.")
	}

	promo, err := a.createPromo(ctx, productCode, maxUses)
	if err != nil {
		return a.promoList(ctx, "Код не создался: "+html.EscapeString(err.Error()))
	}
	return a.promoCard(ctx, promo.Code, "✅ Код создан.")
}

// createPromo подбирает свободный код. Совпадение случайных хвостов
// маловероятно, но обязано заканчиваться новой попыткой, а не ошибкой.
func (a *Admin) createPromo(ctx context.Context, productCode string, maxUses int) (store.Promo, error) {
	for attempt := 0; attempt < 5; attempt++ {
		promo, err := a.repo.CreatePromo(ctx, generateCode(productCode), productCode, maxUses)
		if errors.Is(err, store.ErrPromoExists) {
			continue
		}
		if err != nil {
			return store.Promo{}, err
		}
		return promo, nil
	}
	return store.Promo{}, errors.New("свободный код не подобрался")
}

// promoCard — карточка кода: ссылка, счётчик и переключатель.
func (a *Admin) promoCard(ctx context.Context, code, notice string) bot.Screen {
	promo, err := a.repo.GetPromo(ctx, code)
	if err != nil {
		return a.promoList(ctx, "Код не найден.")
	}

	title := promo.ProductCode
	if p, ok := orders.ByCode(promo.ProductCode); ok {
		title = p.Title
	}

	var b strings.Builder
	if notice != "" {
		b.WriteString(notice + "\n\n")
	}
	fmt.Fprintf(&b, "🎟 <b>%s</b>\n\n", html.EscapeString(promo.Code))
	fmt.Fprintf(&b, "Открывает: <b>%s</b>\n", html.EscapeString(title))
	fmt.Fprintf(&b, "Активаций: <b>%d</b>", promo.Used)
	if left, limited := promo.Left(); limited {
		fmt.Fprintf(&b, " из %d (осталось %d)", promo.MaxUses, left)
	} else {
		b.WriteString(" (без ограничения)")
	}
	if !promo.Active {
		b.WriteString("\n\n⛔️ Код выключен.")
	}

	rows := [][]bot.MenuButton{}
	if link := a.promoLink(promo.Code); link != "" {
		fmt.Fprintf(&b, "\n\nСсылка:\n<code>%s</code>", link)
		rows = append(rows, []bot.MenuButton{{Text: "🔗 Поделиться", URL: shareURL(link)}})
	}

	toggle := bot.MenuButton{
		Text: "⛔️ Выключить",
		Data: fmt.Sprintf("%s%s:off:%s", admPrefix, sectionPromos, promo.Code),
	}
	if !promo.Active {
		toggle = bot.MenuButton{
			Text: "✅ Включить",
			Data: fmt.Sprintf("%s%s:on:%s", admPrefix, sectionPromos, promo.Code),
		}
	}
	rows = append(rows, []bot.MenuButton{toggle}, backRow(sectionPromos))
	return bot.Screen{Text: b.String(), Rows: rows}
}

// promoLink собирает диплинк активации. Без имени бота ссылки нет — тогда
// код придётся раздавать как есть.
func (a *Admin) promoLink(code string) string {
	if a.botUser == "" {
		return ""
	}
	return fmt.Sprintf("https://t.me/%s?start=promo_%s",
		strings.TrimPrefix(a.botUser, "@"), code)
}

func shareURL(link string) string {
	return "https://t.me/share/url?url=" + link
}

func promoLabel(p store.Promo) string {
	mark := "🎟"
	if !p.Active {
		mark = "⛔️"
	}
	if left, limited := p.Left(); limited {
		return fmt.Sprintf("%s %s — %d из %d", mark, p.Code, p.Used, p.Used+left)
	}
	return fmt.Sprintf("%s %s — %d активаций", mark, p.Code, p.Used)
}

func limitLabel(limit int) string {
	if limit == 0 {
		return "♾ Без ограничения"
	}
	return fmt.Sprintf("%d активаций", limit)
}

// generateCode собирает код вида NATAL-7KQ2M: по нему видно, что открывается.
func generateCode(productCode string) string {
	prefix := strings.ToUpper(strings.ReplaceAll(productCode, "_", ""))
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}

	buf := make([]byte, promoSuffix)
	if _, err := rand.Read(buf); err != nil {
		// Источник случайности в Go не отказывает; если это случилось,
		// пусть код будет предсказуемым, но раздача не встанет.
		return prefix + "-" + strings.Repeat(string(promoAlphabet[0]), promoSuffix)
	}
	for i, v := range buf {
		buf[i] = promoAlphabet[int(v)%len(promoAlphabet)]
	}
	return prefix + "-" + string(buf)
}
