package admin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/bot"
	"github.com/faustyu/astrologya/internal/orders"
	"github.com/faustyu/astrologya/internal/store"
)

// fakeUI запоминает нарисованные экраны.
type fakeUI struct {
	sent  []bot.Screen
	edits []bot.Screen
}

func (u *fakeUI) SendScreen(_ context.Context, _ int64, s bot.Screen) (int, error) {
	u.sent = append(u.sent, s)
	return len(u.sent), nil
}

func (u *fakeUI) EditScreen(_ context.Context, _ int64, _ int, s bot.Screen) error {
	u.edits = append(u.edits, s)
	return nil
}

// last возвращает последний нарисованный экран, откуда бы он ни взялся.
func (u *fakeUI) last(t *testing.T) bot.Screen {
	t.Helper()
	if len(u.edits) > 0 {
		return u.edits[len(u.edits)-1]
	}
	if len(u.sent) > 0 {
		return u.sent[len(u.sent)-1]
	}
	t.Fatal("no screen was drawn")
	return bot.Screen{}
}

func (u *fakeUI) buttons(t *testing.T) []bot.MenuButton {
	t.Helper()
	var out []bot.MenuButton
	for _, row := range u.last(t).Rows {
		out = append(out, row...)
	}
	return out
}

type fakeRefunder struct {
	calls []string
	err   error
}

func (f *fakeRefunder) RefundStars(_ context.Context, tgID int64, chargeID string) error {
	f.calls = append(f.calls, chargeID)
	return f.err
}

func newScreens(t *testing.T, repo *fakeRepo) (*Admin, *fakeUI, *fakeRefunder) {
	t.Helper()
	ui, refunder := &fakeUI{}, &fakeRefunder{}
	a := newAdmin(t, repo, &fakePosts{}, &fakeSender{}).
		WithScreens(ui, refunder, "@astro_bot")
	return a, ui, refunder
}

func testPayment() store.PaymentInfo {
	return store.PaymentInfo{
		ID: 12, OrderID: 3, ChargeID: "charge-1", UserID: 5, TelegramID: 777,
		Username: "alice", ProductCode: orders.Natal, Stars: 150,
		Status: "paid", PaidAt: time.Date(2026, 8, 9, 10, 0, 0, 0, time.UTC),
	}
}

// Чужой Telegram ID не должен даже узнать, что кнопки админки существуют.
func TestStrangersCannotPressAdminButtons(t *testing.T) {
	a, ui, _ := newScreens(t, &fakeRepo{})

	if a.Navigate(context.Background(), 999, 999, 1, admPrefix+sectionStats) {
		t.Fatal("a stranger's callback was handled")
	}
	if len(ui.edits)+len(ui.sent) != 0 {
		t.Error("a stranger must see nothing")
	}
}

func TestUserCallbacksAreNotAdminButtons(t *testing.T) {
	a, _, _ := newScreens(t, &fakeRepo{})

	if a.Navigate(context.Background(), adminID, adminID, 1, "nav:main") {
		t.Fatal("a menu callback must stay with the user menu")
	}
}

// /admin открывает экран с кнопками, а не стену текста.
func TestAdminCommandOpensTheScreen(t *testing.T) {
	a, ui, _ := newScreens(t, &fakeRepo{})

	a.Handle(context.Background(), adminID, adminID, "/admin")

	if len(ui.sent) != 1 {
		t.Fatalf("screens = %d, want 1", len(ui.sent))
	}
	if len(ui.last(t).Rows) == 0 {
		t.Error("the admin screen must offer buttons")
	}
}

// Из каждого раздела есть выход назад: тупик заставляет набирать команду.
func TestEveryAdminScreenHasAWayBack(t *testing.T) {
	repo := &fakeRepo{payments: []store.PaymentInfo{testPayment()}}
	a, ui, _ := newScreens(t, repo)
	ctx := context.Background()

	for _, section := range []string{
		sectionStats, sectionHealth, sectionPosts, sectionPromos,
		sectionPay, sectionBans, sectionCast, sectionCommand,
	} {
		if !a.Navigate(ctx, adminID, adminID, 1, admPrefix+section) {
			t.Fatalf("%s: callback not handled", section)
		}
		var back bool
		for _, b := range ui.buttons(t) {
			if strings.HasPrefix(b.Data, admPrefix) {
				back = true
			}
		}
		if !back {
			t.Errorf("%s: no way back", section)
		}
	}
}

func TestPromoCreationTakesTwoTaps(t *testing.T) {
	repo := &fakeRepo{}
	a, ui, _ := newScreens(t, repo)
	ctx := context.Background()

	// Первый экран предлагает товары, но бесплатный среди них не появляется.
	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionPromos+":new")
	for _, b := range ui.buttons(t) {
		if strings.Contains(b.Data, orders.TransitWeek) {
			t.Error("a free product has nothing to open with a promo code")
		}
	}

	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionPromos+":new:"+orders.Natal)
	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionPromos+":new:"+orders.Natal+":10")

	if len(repo.created) != 1 {
		t.Fatalf("created = %v, want one code", repo.created)
	}
	got := repo.created[0]
	if got.ProductCode != orders.Natal || got.MaxUses != 10 {
		t.Errorf("promo = %#v, want a natal chart limited to 10", got)
	}
	if !strings.Contains(ui.last(t).Text, "start=promo_"+got.Code) {
		t.Errorf("the card must show the ready link:\n%s", ui.last(t).Text)
	}
}

// Код подбирается заново, если такой уже занят.
func TestPromoCodeCollisionIsRetried(t *testing.T) {
	repo := &fakeRepo{createErr: store.ErrPromoExists}
	a, ui, _ := newScreens(t, repo)

	a.Navigate(context.Background(), adminID, adminID, 1,
		admPrefix+sectionPromos+":new:"+orders.Natal+":1")

	if len(repo.created) != 0 {
		t.Fatal("a taken code must not be stored")
	}
	if !strings.Contains(ui.last(t).Text, "не создался") {
		t.Errorf("screen = %q, want the failure explained", ui.last(t).Text)
	}
}

func TestPromoCanBeSwitchedOff(t *testing.T) {
	repo := &fakeRepo{promos: []store.Promo{
		{Code: "NATAL-ABCDE", ProductCode: orders.Natal, Active: true},
	}}
	a, ui, _ := newScreens(t, repo)

	a.Navigate(context.Background(), adminID, adminID, 1,
		admPrefix+sectionPromos+":off:NATAL-ABCDE")

	active, switched := repo.toggled["NATAL-ABCDE"]
	if !switched || active {
		t.Errorf("toggled = %v, want the code disabled", repo.toggled)
	}
	if !strings.Contains(ui.last(t).Text, "выключен") {
		t.Errorf("card = %q, want the state shown", ui.last(t).Text)
	}
}

// Возврат — необратимое действие, поэтому одного нажатия мало.
func TestRefundAsksBeforeReturningStars(t *testing.T) {
	repo := &fakeRepo{payments: []store.PaymentInfo{testPayment()}}
	a, ui, refunder := newScreens(t, repo)

	a.Navigate(context.Background(), adminID, adminID, 1, admPrefix+sectionPay+":ask:12")

	if len(refunder.calls) != 0 {
		t.Fatal("stars must not be returned before the confirmation")
	}
	if !strings.Contains(ui.last(t).Text, "Вернуть") {
		t.Errorf("screen = %q, want a confirmation question", ui.last(t).Text)
	}
}

func TestRefundReturnsStarsAndKeepsTheAccess(t *testing.T) {
	repo := &fakeRepo{payments: []store.PaymentInfo{testPayment()}}
	a, ui, refunder := newScreens(t, repo)

	a.Navigate(context.Background(), adminID, adminID, 1, admPrefix+sectionPay+":do:12")

	if len(refunder.calls) != 1 || refunder.calls[0] != "charge-1" {
		t.Fatalf("refund calls = %v, want the charge id", refunder.calls)
	}
	// Пометка ставится до обращения к API: иначе служебное сообщение о
	// возврате прилетит раньше и забанит покупателя за наш же возврат.
	if len(repo.marked) != 1 {
		t.Fatalf("marked = %v, want the payment marked first", repo.marked)
	}
	if len(repo.restored) != 0 {
		t.Error("a successful refund must not be rolled back")
	}
	if len(repo.banned) != 0 {
		t.Error("a refund of the owner's own will must not ban anybody")
	}
	if !strings.Contains(ui.last(t).Text, "Вернул") {
		t.Errorf("screen = %q, want the result", ui.last(t).Text)
	}
}

// Отказ Bot API не должен оставлять платёж помеченным: звёзды остались у нас.
func TestFailedRefundRollsTheMarkBack(t *testing.T) {
	repo := &fakeRepo{payments: []store.PaymentInfo{testPayment()}}
	a, ui, refunder := newScreens(t, repo)
	refunder.err = errors.New("CHARGE_ALREADY_REFUNDED")

	a.Navigate(context.Background(), adminID, adminID, 1, admPrefix+sectionPay+":do:12")

	if len(repo.restored) != 1 {
		t.Fatalf("restored = %v, want the mark rolled back", repo.restored)
	}
	if !strings.Contains(ui.last(t).Text, "отказал") {
		t.Errorf("screen = %q, want the refusal shown", ui.last(t).Text)
	}
}

func TestAlreadyRefundedPaymentOffersNoButton(t *testing.T) {
	payment := testPayment()
	payment.Status, payment.RefundedBy = "refunded", store.RefundByAdmin
	repo := &fakeRepo{payments: []store.PaymentInfo{payment}}
	a, ui, _ := newScreens(t, repo)

	a.Navigate(context.Background(), adminID, adminID, 1, admPrefix+sectionPay+":one:12")

	for _, b := range ui.buttons(t) {
		if strings.Contains(b.Data, ":do:") || strings.Contains(b.Data, ":ask:") {
			t.Errorf("a refunded payment still offers %q", b.Text)
		}
	}
}

// Рассылка с экрана спрашивает подтверждение и только потом уходит людям.
func TestBroadcastFromTheScreenIsConfirmed(t *testing.T) {
	repo := &fakeRepo{ids: []int64{1, 2}}
	sender := &fakeSender{}
	ui := &fakeUI{}
	a := newAdmin(t, repo, &fakePosts{}, sender).WithScreens(ui, &fakeRefunder{}, "@astro_bot")
	ctx := context.Background()

	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionCast)
	if !a.Handle(ctx, adminID, adminID, "Привет всем") {
		t.Fatal("the awaited text must be taken by the admin panel")
	}
	if len(sender.messages) != 0 {
		t.Fatal("nothing may be sent before the confirmation")
	}

	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionCast+":ok")
	if len(sender.messages) != 2 {
		t.Fatalf("messages = %d, want one per user", len(sender.messages))
	}
	if sender.messages[0].text != "Привет всем" {
		t.Errorf("broadcast text = %q", sender.messages[0].text)
	}
}

// Набранная команда прерывает ожидание текста, а не улетает в рассылку.
func TestCommandInterruptsTheAwaitedInput(t *testing.T) {
	repo := &fakeRepo{ids: []int64{1}}
	sender := &fakeSender{}
	a := newAdmin(t, repo, &fakePosts{}, sender).WithScreens(&fakeUI{}, &fakeRefunder{}, "@astro_bot")
	ctx := context.Background()

	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionCast)
	a.Handle(ctx, adminID, adminID, "/stats")

	if a.draft != "" {
		t.Errorf("draft = %q, want the command not treated as the broadcast text", a.draft)
	}
}

func TestBanFromTheScreenTakesTheIDAsText(t *testing.T) {
	repo := &fakeRepo{}
	a, _, _ := newScreens(t, repo)
	ctx := context.Background()

	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionBans+":add")
	a.Handle(ctx, adminID, adminID, "777 спам в личке")

	if repo.banned[777] != "спам в личке" {
		t.Errorf("banned = %v, want 777 with the reason", repo.banned)
	}
}

// Уход на другой экран отменяет ожидание текста.
func TestLeavingTheScreenCancelsTheAwaitedInput(t *testing.T) {
	repo := &fakeRepo{ids: []int64{1}}
	sender := &fakeSender{}
	a := newAdmin(t, repo, &fakePosts{}, sender).WithScreens(&fakeUI{}, &fakeRefunder{}, "@astro_bot")
	ctx := context.Background()

	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionCast)
	a.Navigate(ctx, adminID, adminID, 1, admPrefix+sectionStats)

	if a.Handle(ctx, adminID, adminID, "случайный текст") {
		t.Fatal("an abandoned screen must not swallow the next message")
	}
	if len(sender.messages) != 0 {
		t.Errorf("messages = %v, want nothing sent to users", sender.messages)
	}
}
