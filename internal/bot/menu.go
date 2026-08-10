package bot

import (
	"context"
	"fmt"
	"strings"

	"github.com/faustyu/astrologya/internal/render"
)

// navPrefix помечает переходы по экранам меню.
const navPrefix = "nav:"

// Экраны меню. Значение уезжает в callback_data, поэтому короткое.
const (
	screenMain     = "main"
	screenCatalog  = "catalog"
	screenBirth    = "birth"
	screenBirthNew = "birth_new"
	screenInvite   = "invite"
	screenMore     = "more"
	screenHelp     = "help"
	screenDelete   = "delete"
	screenDeleteOK = "delete_ok"
)

// MenuButton — кнопка экрана. Ровно одно из Data и URL непустое: первое
// ведёт на другой экран, второе — наружу.
type MenuButton struct {
	Text string
	Data string
	URL  string
}

// Screen — экран меню: текст и кнопки под ним.
type Screen struct {
	Text string
	Rows [][]MenuButton
}

// MenuStore — то, что меню показывает о человеке.
type MenuStore interface {
	EnsureUser(ctx context.Context, tgID int64, username, firstName string) (int64, error)
	LatestCharts(ctx context.Context, userID int64, limit int) ([]int64, error)
	DeleteUser(ctx context.Context, tgID int64) error
}

// MenuUI — то, что меню умеет в Telegram.
type MenuUI interface {
	SendScreen(ctx context.Context, chatID int64, s Screen) (int, error)
	EditScreen(ctx context.Context, chatID int64, messageID int, s Screen) error
}

// Menu рисует экраны и водит по ним. Переход редактирует то же сообщение,
// поэтому чат не зарастает копиями меню.
type Menu struct {
	ui      MenuUI
	store   MenuStore
	emoji   *render.EmojiRenderer
	channel string
	botUser string
	// catalog отдаёт экран разборов. Каталог живёт в OrderFlow, а меню
	// только показывает его, поэтому связь — функцией, а не зависимостью.
	catalog func(ctx context.Context, b Buyer) (Screen, error)
}

func NewMenu(ui MenuUI, store MenuStore, emoji *render.EmojiRenderer,
	channel, botUser string, catalog func(ctx context.Context, b Buyer) (Screen, error),
) *Menu {
	return &Menu{ui: ui, store: store, emoji: emoji,
		channel: channel, botUser: botUser, catalog: catalog}
}

// Show открывает главный экран новым сообщением.
func (m *Menu) Show(ctx context.Context, b Buyer) error {
	s, err := m.screen(ctx, screenMain, b)
	if err != nil {
		return err
	}
	_, err = m.ui.SendScreen(ctx, b.ChatID, s)
	return err
}

// Open открывает экран по имени новым сообщением: нужен командам-алиасам,
// которые приходят текстом и своего сообщения с меню не имеют.
func (m *Menu) Open(ctx context.Context, b Buyer, screen string) error {
	s, err := m.screen(ctx, screen, b)
	if err != nil {
		return err
	}
	_, err = m.ui.SendScreen(ctx, b.ChatID, s)
	return err
}

// Navigate обрабатывает нажатие кнопки меню и перерисовывает сообщение.
// Возвращает false, если данные кнопки к меню не относятся.
func (m *Menu) Navigate(ctx context.Context, b Buyer, messageID int, data string) (bool, error) {
	name, ok := strings.CutPrefix(data, navPrefix)
	if !ok {
		return false, nil
	}

	// Удаление данных — единственный экран с побочным эффектом: сначала
	// действие, потом уже отрисовка результата.
	if name == screenDeleteOK {
		if err := m.store.DeleteUser(ctx, b.TelegramID); err != nil {
			return true, err
		}
	}

	s, err := m.screen(ctx, name, b)
	if err != nil {
		return true, err
	}
	return true, m.ui.EditScreen(ctx, b.ChatID, messageID, s)
}

// screen собирает экран по имени. Неизвестное имя отдаёт главный экран:
// callback от кнопки старой версии бота не должен упираться в тишину.
func (m *Menu) screen(ctx context.Context, name string, b Buyer) (Screen, error) {
	switch name {
	case screenCatalog:
		return m.catalog(ctx, b)
	case screenBirth:
		return m.birthScreen(ctx, b)
	case screenInvite:
		return m.inviteScreen(ctx, b)
	case screenMore:
		return m.moreScreen(), nil
	case screenHelp:
		return m.helpScreen(), nil
	case screenDelete:
		return m.deleteScreen(), nil
	case screenDeleteOK:
		return m.deletedScreen(), nil
	}
	return m.mainScreen(), nil
}

func (m *Menu) mainScreen() Screen {
	var b strings.Builder

	b.WriteString("🔮 <b>Астрология</b>\n\n")
	fmt.Fprintf(&b, "%s Каждое утро в канале выходит гороскоп на день. Не переписанный "+
		"откуда-то, а собранный по реальным положениям планет: аспекты, фаза Луны, "+
		"лунный день, восход и закат — всё считается на момент публикации.\n\n",
		m.emoji.Render("megaphone"))
	fmt.Fprintf(&b, "%s <b>Личные разборы</b> считаются по твоей карте рождения. "+
		"Первый прогноз — бесплатно.",
		m.emoji.Render("profile"))

	rows := [][]MenuButton{
		{{Text: "🔮 Разборы", Data: navPrefix + screenCatalog}},
		{{Text: "✍️ Моя карта рождения", Data: navPrefix + screenBirth}},
		{{Text: "🎁 Пригласить друзей", Data: navPrefix + screenInvite}},
	}
	if link := channelLink(m.channel); link != "" {
		rows = append(rows, []MenuButton{
			{Text: "📣 Канал", URL: link},
			{Text: "⚙️ Ещё", Data: navPrefix + screenMore},
		})
	} else {
		rows = append(rows, []MenuButton{{Text: "⚙️ Ещё", Data: navPrefix + screenMore}})
	}
	return Screen{Text: b.String(), Rows: rows}
}

func (m *Menu) birthScreen(ctx context.Context, b Buyer) (Screen, error) {
	label := "✍️ Ввести данные"
	text := fmt.Sprintf("%s <b>Карта рождения</b>\n\n"+
		"Пока её нет. Разборы без неё не посчитать: нужны дата, время и место "+
		"рождения. Это одна минута — спрошу по шагам.",
		m.emoji.Render("write"))

	charts, err := m.charts(ctx, b)
	if err != nil {
		return Screen{}, err
	}
	if len(charts) > 0 {
		label = "✍️ Ввести ещё одну"
		text = fmt.Sprintf("%s <b>Карта рождения</b>\n\n"+
			"Данные сохранены — разборы считаются по ним.\n\n"+
			"Вторая карта нужна для совместимости: введи данные партнёра, "+
			"и товар «Совместимость» станет доступен.",
			m.emoji.Render("check"))
	}

	return Screen{
		Text: text,
		Rows: [][]MenuButton{
			{{Text: label, Data: navPrefix + screenBirthNew}},
			backRow(screenMain),
		},
	}, nil
}

func (m *Menu) inviteScreen(ctx context.Context, b Buyer) (Screen, error) {
	if m.botUser == "" {
		return Screen{
			Text: "Приглашения пока недоступны.",
			Rows: [][]MenuButton{backRow(screenMain)},
		}, nil
	}

	userID, err := m.store.EnsureUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		return Screen{}, err
	}
	link := fmt.Sprintf("https://t.me/%s?start=%s%d",
		strings.TrimPrefix(m.botUser, "@"), referralPrefix, userID)

	text := fmt.Sprintf("%s <b>Приглашай друзей</b>\n\n"+
		"Трое, кто дойдёт до первого разбора, открывают тебе натальную карту "+
		"бесплатно — это 150 ⭐.\n\nТвоя ссылка:\n<code>%s</code>",
		m.emoji.Render("gift"), link)

	return Screen{
		Text: text,
		Rows: [][]MenuButton{
			{{Text: "🔗 Поделиться", URL: shareURL(link)}},
			backRow(screenMain),
		},
	}, nil
}

func (m *Menu) moreScreen() Screen {
	return Screen{
		Text: fmt.Sprintf("%s <b>Ещё</b>", m.emoji.Render("settings")),
		Rows: [][]MenuButton{
			{{Text: "ℹ️ Как это работает", Data: navPrefix + screenHelp}},
			{{Text: "❌ Удалить мои данные", Data: navPrefix + screenDelete}},
			backRow(screenMain),
		},
	}
}

func (m *Menu) helpScreen() Screen {
	var b strings.Builder

	fmt.Fprintf(&b, "%s <b>Как это работает</b>\n\n", m.emoji.Render("info"))
	fmt.Fprintf(&b, "%s Положения планет считаются локально по швейцарским "+
		"эфемеридам — той же библиотеке, на которой работают профессиональные "+
		"астрологические программы.\n\n", m.emoji.Render("stats"))
	fmt.Fprintf(&b, "%s По дате, времени и месту рождения строится твоя карта. "+
		"Разбор опирается на неё, а не на общие слова про знак зодиака.\n\n",
		m.emoji.Render("pin"))
	fmt.Fprintf(&b, "%s Оплата — звёздами Telegram. Расчёт занимает пару минут, "+
		"готовый разбор приходит сюда же.\n\n", m.emoji.Render("coin"))
	fmt.Fprintf(&b, "%s Данные хранятся только ради разборов и удаляются по "+
		"первому требованию — кнопка в разделе «Ещё».", m.emoji.Render("eye"))

	return Screen{Text: b.String(), Rows: [][]MenuButton{backRow(screenMore)}}
}

func (m *Menu) deleteScreen() Screen {
	return Screen{
		Text: fmt.Sprintf("%s <b>Удалить данные?</b>\n\n"+
			"Уйдут карты рождения, заказы и история разборов. Отменить это нельзя.",
			m.emoji.Render("cross")),
		Rows: [][]MenuButton{
			{{Text: "❌ Да, удалить", Data: navPrefix + screenDeleteOK}},
			{{Text: "← Отмена", Data: navPrefix + screenMore}},
		},
	}
}

func (m *Menu) deletedScreen() Screen {
	return Screen{
		Text: fmt.Sprintf("%s Данные удалены. Чтобы начать заново — открой "+
			"«Моя карта рождения».", m.emoji.Render("check")),
		Rows: [][]MenuButton{{{Text: "🏠 В меню", Data: navPrefix + screenMain}}},
	}
}

// charts достаёт карты рождения, заводя пользователя при необходимости.
func (m *Menu) charts(ctx context.Context, b Buyer) ([]int64, error) {
	userID, err := m.store.EnsureUser(ctx, b.TelegramID, b.Username, b.FirstName)
	if err != nil {
		return nil, err
	}
	return m.store.LatestCharts(ctx, userID, 2)
}

func backRow(target string) []MenuButton {
	return []MenuButton{{Text: "← Назад", Data: navPrefix + target}}
}

// channelLink превращает @username канала в ссылку. Канал, заданный
// числовым id, публичной ссылки не имеет — кнопки тогда не будет.
func channelLink(channel string) string {
	name, ok := strings.CutPrefix(channel, "@")
	if !ok || name == "" {
		return ""
	}
	return "https://t.me/" + name
}

// shareURL заворачивает приглашение в диалог «переслать» Telegram.
func shareURL(link string) string {
	return "https://t.me/share/url?url=" + link
}
