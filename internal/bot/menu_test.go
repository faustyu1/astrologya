package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/faustyu/astrologya/internal/render"
)

type fakeMenuStore struct {
	userID  int64
	charts  []int64
	deleted []int64
}

func (f *fakeMenuStore) EnsureUser(context.Context, int64, string, string) (int64, error) {
	if f.userID == 0 {
		f.userID = 7
	}
	return f.userID, nil
}

func (f *fakeMenuStore) LatestCharts(context.Context, int64, int) ([]int64, error) {
	return f.charts, nil
}

func (f *fakeMenuStore) DeleteUser(_ context.Context, tgID int64) error {
	f.deleted = append(f.deleted, tgID)
	return nil
}

func newTestMenu(store *fakeMenuStore) (*Menu, *fakeUI) {
	ui := &fakeUI{}
	catalog := func(context.Context, Buyer) (Screen, error) {
		return Screen{Text: "каталог", Rows: [][]MenuButton{backRow(screenMain)}}, nil
	}
	return NewMenu(ui, store, render.NewEmojiRenderer(false),
		"@astro_channel", "@astro_bot", catalog), ui
}

func testMenuBuyer() Buyer {
	return Buyer{TelegramID: 555, ChatID: 555, Username: "alice", FirstName: "Алиса"}
}

// screenNames — все экраны, которые человек может открыть кнопкой.
var screenNames = []string{
	screenMain, screenCatalog, screenBirth, screenInvite,
	screenMore, screenHelp, screenDelete, screenDeleteOK,
}

// Смысл всей затеи: человек не должен ничего набирать. Ни один экран не
// вправе отсылать к команде — если текст просит «отправь /birthday»,
// значит кнопки для этого нет.
func TestNoScreenTellsTheUserToTypeACommand(t *testing.T) {
	m, _ := newTestMenu(&fakeMenuStore{})

	for _, name := range screenNames {
		s, err := m.screen(context.Background(), name, testMenuBuyer())
		if err != nil {
			t.Fatalf("screen %q: %v", name, err)
		}
		for _, cmd := range []string{"/start", "/birthday", "/order", "/invite", "/delete_me", "/help"} {
			if strings.Contains(s.Text, cmd) {
				t.Errorf("screen %q tells the user to type %q:\n%s", name, cmd, s.Text)
			}
		}
	}
}

// Из любого экрана должен быть выход: тупик заставляет звать /start.
func TestEveryScreenHasAWayOut(t *testing.T) {
	m, _ := newTestMenu(&fakeMenuStore{})

	for _, name := range screenNames {
		s, err := m.screen(context.Background(), name, testMenuBuyer())
		if err != nil {
			t.Fatalf("screen %q: %v", name, err)
		}
		if name == screenMain {
			continue
		}
		if len(s.Rows) == 0 {
			t.Errorf("screen %q has no buttons at all", name)
			continue
		}
		var back bool
		for _, row := range s.Rows {
			for _, b := range row {
				if strings.HasPrefix(b.Data, navPrefix) {
					back = true
				}
			}
		}
		if !back {
			t.Errorf("screen %q offers no way back", name)
		}
	}
}

func TestMainScreenLinksTheChannel(t *testing.T) {
	m, _ := newTestMenu(&fakeMenuStore{})

	s := m.mainScreen()
	var found bool
	for _, row := range s.Rows {
		for _, b := range row {
			if b.URL == "https://t.me/astro_channel" {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("main screen has no channel button:\n%#v", s.Rows)
	}
}

// Канал, заданный числовым id, публичной ссылки не имеет — кнопки быть не
// должно, иначе она уводит в никуда.
func TestMainScreenSkipsTheChannelButtonWithoutAUsername(t *testing.T) {
	ui := &fakeUI{}
	m := NewMenu(ui, &fakeMenuStore{}, render.NewEmojiRenderer(false),
		"-1001234567890", "@astro_bot",
		func(context.Context, Buyer) (Screen, error) { return Screen{}, nil })

	for _, row := range m.mainScreen().Rows {
		for _, b := range row {
			if b.URL != "" {
				t.Errorf("unexpected link button %q", b.URL)
			}
		}
	}
}

func TestInviteScreenCarriesTheDeepLink(t *testing.T) {
	m, _ := newTestMenu(&fakeMenuStore{userID: 7})

	s, err := m.screen(context.Background(), screenInvite, testMenuBuyer())
	if err != nil {
		t.Fatalf("invite screen: %v", err)
	}
	if !strings.Contains(s.Text, "https://t.me/astro_bot?start=ref_7") {
		t.Errorf("invite screen = %q, want the deep link", s.Text)
	}
}

func TestBirthScreenReflectsSavedData(t *testing.T) {
	empty, _ := newTestMenu(&fakeMenuStore{})
	s, err := empty.screen(context.Background(), screenBirth, testMenuBuyer())
	if err != nil {
		t.Fatalf("birth screen: %v", err)
	}
	if !strings.Contains(s.Text, "Пока её нет") {
		t.Errorf("without a chart the screen must say so:\n%s", s.Text)
	}

	saved, _ := newTestMenu(&fakeMenuStore{charts: []int64{1}})
	s, err = saved.screen(context.Background(), screenBirth, testMenuBuyer())
	if err != nil {
		t.Fatalf("birth screen: %v", err)
	}
	if !strings.Contains(s.Text, "Данные сохранены") {
		t.Errorf("with a chart the screen must confirm it:\n%s", s.Text)
	}
}

// Переход по меню правит то же сообщение: иначе чат зарастает копиями.
func TestNavigateEditsTheSameMessage(t *testing.T) {
	m, ui := newTestMenu(&fakeMenuStore{})

	handled, err := m.Navigate(context.Background(), testMenuBuyer(), 42, navPrefix+screenMore)
	if err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if !handled {
		t.Fatal("nav callback was not handled")
	}
	if ui.edits != 1 || ui.sends != 0 {
		t.Errorf("edits = %d, sends = %d; navigation must edit in place", ui.edits, ui.sends)
	}
}

func TestNavigateIgnoresForeignCallbacks(t *testing.T) {
	m, ui := newTestMenu(&fakeMenuStore{})

	handled, err := m.Navigate(context.Background(), testMenuBuyer(), 42, callbackPrefix+"natal")
	if err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if handled {
		t.Error("an order callback must not be treated as navigation")
	}
	if ui.edits != 0 {
		t.Error("a foreign callback must not redraw the screen")
	}
}

// Удаление данных срабатывает только на подтверждающем экране: экран
// вопроса ничего стирать не должен.
func TestDeleteHappensOnlyAfterConfirmation(t *testing.T) {
	store := &fakeMenuStore{}
	m, _ := newTestMenu(store)
	ctx := context.Background()

	if _, err := m.Navigate(ctx, testMenuBuyer(), 1, navPrefix+screenDelete); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if len(store.deleted) != 0 {
		t.Fatalf("data deleted at the question screen: %v", store.deleted)
	}

	if _, err := m.Navigate(ctx, testMenuBuyer(), 1, navPrefix+screenDeleteOK); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != 555 {
		t.Errorf("deleted = %v, want [555]", store.deleted)
	}
}

// Кнопка из старой версии бота не должна упираться в тишину.
func TestUnknownScreenFallsBackToMain(t *testing.T) {
	m, _ := newTestMenu(&fakeMenuStore{})

	s, err := m.screen(context.Background(), "такого-экрана-нет", testMenuBuyer())
	if err != nil {
		t.Fatalf("screen: %v", err)
	}
	if s.Text != m.mainScreen().Text {
		t.Errorf("unknown screen = %q, want the main one", s.Text)
	}
}
