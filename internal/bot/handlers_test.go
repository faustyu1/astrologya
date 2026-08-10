package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/orders"
)

func TestResolveChatID(t *testing.T) {
	channel, err := ResolveChatID("@astrologyanescam")
	if err != nil {
		t.Fatalf("channel: %v", err)
	}
	if channel.Username != "@astrologyanescam" || channel.ID != 0 {
		t.Errorf("channel resolved to %#v", channel)
	}

	private, err := ResolveChatID("1415937101")
	if err != nil {
		t.Fatalf("private chat: %v", err)
	}
	if private.ID != 1415937101 || private.Username != "" {
		t.Errorf("private chat resolved to %#v", private)
	}

	if _, err := ResolveChatID("не-айди"); err == nil {
		t.Error("expected an error for a value that is neither @username nor a number")
	}
}

// fakeBirthStore закрывает интерфейс BirthStore для проверок доступа.
type fakeBirthStore struct {
	banned        bool
	userID        int64
	refunded      []string
	refundErr     error
	refundByAdmin bool
	referrals     [][2]int64
	referalErr    error
	// promo — код, который сработает, и товар, который он открывает.
	charts       []int64
	promo        string
	promoProduct string
	promoErr     error
	redeemed     []string
}

func (f *fakeBirthStore) CreateUser(context.Context, int64, string, string) (int64, error) {
	if f.userID == 0 {
		f.userID = 42
	}
	return f.userID, nil
}

func (f *fakeBirthStore) SaveBirth(context.Context, int64, BirthData) (int64, error) {
	return 1, nil
}

func (f *fakeBirthStore) IsBanned(context.Context, int64) (bool, error) { return f.banned, nil }

func (f *fakeBirthStore) LatestCharts(_ context.Context, _ int64, limit int) ([]int64, error) {
	if len(f.charts) > limit {
		return f.charts[:limit], nil
	}
	return f.charts, nil
}

func (f *fakeBirthStore) LinkReferral(_ context.Context, inviterID, inviteeID int64) error {
	f.referrals = append(f.referrals, [2]int64{inviterID, inviteeID})
	return f.referalErr
}

func (f *fakeBirthStore) RefundPayment(_ context.Context, chargeID string) (int64, bool, error) {
	f.refunded = append(f.refunded, chargeID)
	return f.userID, f.refundByAdmin, f.refundErr
}

func (f *fakeBirthStore) RedeemPromo(_ context.Context, code string, _ int64) (string, error) {
	f.redeemed = append(f.redeemed, code)
	if f.promoErr != nil {
		return "", f.promoErr
	}
	if code != f.promo {
		return "", ErrPromoUnknown
	}
	return f.promoProduct, nil
}

func testMessage(text string) *telego.Message {
	return &telego.Message{
		Chat: telego.Chat{ID: 555, Type: telego.ChatTypePrivate},
		From: &telego.User{ID: 555, Username: "alice", FirstName: "Алиса"},
		Text: text,
	}
}

// После возврата доступ закрыт для всего, кроме /start.
func TestBannedUserGetsOnlyTheExplanation(t *testing.T) {
	store := &fakeBirthStore{banned: true}
	sender := &fakeSender{}
	h := &Handler{sender: sender, store: store,
		fsm: NewFSM(fakeGeocoder{}, stubZones{name: "Europe/Moscow"})}

	h.handleMessage(context.Background(), testMessage("/order"))
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0], "доступ к разборам закрыт") {
		t.Fatalf("reply = %v, want the ban notice", sender.sent)
	}

	h.handleMessage(context.Background(), testMessage("/start"))
	if len(sender.sent) != 2 || !strings.Contains(sender.sent[1], "доступ к разборам закрыт") {
		t.Fatalf("start reply = %v, want the ban notice too", sender.sent)
	}
}

func TestRefundClosesAccess(t *testing.T) {
	store := &fakeBirthStore{}
	sender := &fakeSender{}
	h := &Handler{sender: sender, store: store}

	msg := testMessage("")
	msg.RefundedPayment = &telego.RefundedPayment{
		Currency:                "XTR",
		TotalAmount:             150,
		TelegramPaymentChargeID: "charge-1",
	}
	h.handleMessage(context.Background(), msg)

	if len(store.refunded) != 1 || store.refunded[0] != "charge-1" {
		t.Fatalf("refunded = %v, want charge-1", store.refunded)
	}
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0], "возвращены") {
		t.Errorf("reply = %v, want a refund notice", sender.sent)
	}
}

func TestReferralDeepLinkBindsTheInvitee(t *testing.T) {
	store := &fakeBirthStore{userID: 7}
	h := &Handler{sender: &fakeSender{}, store: store}

	h.handleMessage(context.Background(), testMessage("/start ref_3"))

	if len(store.referrals) != 1 {
		t.Fatalf("referrals = %v, want one link", store.referrals)
	}
	if store.referrals[0] != [2]int64{3, 7} {
		t.Errorf("link = %v, want inviter 3 and invitee 7", store.referrals[0])
	}
}

func newTestHandler(store *fakeBirthStore) (*Handler, *fakeUI) {
	menu, ui := newTestMenu(&fakeMenuStore{userID: 7})
	h := &Handler{
		sender: &fakeSender{},
		ui:     ui,
		menu:   menu,
		fsm:    NewFSM(fakeGeocoder{}, stubZones{name: "Europe/Moscow"}),
		store:  store,
	}
	return h, ui
}

// /start — единственная команда, оставшаяся в меню Telegram, и она обязана
// открывать экран с кнопками, а не стену текста.
func TestStartOpensTheMenu(t *testing.T) {
	h, ui := newTestHandler(&fakeBirthStore{})

	h.handleMessage(context.Background(), testMessage("/start"))

	if ui.sends != 1 {
		t.Fatalf("sends = %d, want 1", ui.sends)
	}
	if len(ui.last(t).Rows) == 0 {
		t.Error("the start screen must offer buttons")
	}
}

// Команд в меню больше нет, но набранные вручную и пришедшие диплинком
// продолжают работать: на них ссылаются уже опубликованные посты.
func TestOldCommandsStillOpenTheirScreens(t *testing.T) {
	ctx := context.Background()

	for _, tc := range []struct{ command, want string }{
		{"/order", "каталог"},
		{"/start order", "каталог"},
		{"/invite", "start=ref_7"},
		{"/help", "Как это работает"},
		{"/delete_me", "Удалить данные?"},
	} {
		h, ui := newTestHandler(&fakeBirthStore{})
		h.handleMessage(ctx, testMessage(tc.command))

		if ui.sends != 1 {
			t.Errorf("%s: sends = %d, want 1", tc.command, ui.sends)
			continue
		}
		if got := ui.last(t).Text; !strings.Contains(got, tc.want) {
			t.Errorf("%s opened %q, want it to contain %q", tc.command, got, tc.want)
		}
	}
}

// Свободный текст никому не адресован: вместо молчания показываем меню.
func TestFreeTextOpensTheMenu(t *testing.T) {
	h, ui := newTestHandler(&fakeBirthStore{})

	h.handleMessage(context.Background(), testMessage("привет, что ты умеешь"))

	if ui.sends != 1 {
		t.Fatalf("sends = %d, want 1", ui.sends)
	}
	if len(ui.last(t).Rows) == 0 {
		t.Error("the fallback screen must offer buttons")
	}
}

// Варианты ответа в диалоге о рождении — кнопки, а не просьба напечатать.
func TestBirthDialogOffersButtons(t *testing.T) {
	h, ui := newTestHandler(&fakeBirthStore{})

	h.startBirth(context.Background(), testMenuBuyer())

	var found bool
	for _, row := range ui.last(t).Rows {
		for _, b := range row {
			if strings.HasPrefix(b.Data, fsmPrefix) {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("birth dialog offers no buttons:\n%#v", ui.last(t).Rows)
	}
}

// Кнопка «Ввести данные» начинает сбор заново, а не подхватывает диалог,
// брошенный на шаге времени рождения.
func TestBirthButtonRestartsTheDialog(t *testing.T) {
	h, ui := newTestHandler(&fakeBirthStore{})
	ctx := context.Background()
	b := testMenuBuyer()

	h.startBirth(ctx, b)
	h.runFSM(ctx, b, "15.05.1990") // дошли до вопроса о времени
	h.startBirth(ctx, b)

	if got := ui.last(t).Text; !strings.Contains(got, "дату рождения") {
		t.Errorf("restarted dialog asks %q, want the date question", got)
	}
}

// Промокод приходит диплинком, как приглашение, и сразу открывает товар.
func TestPromoDeepLinkOpensTheProduct(t *testing.T) {
	store := &fakeBirthStore{userID: 7, promo: "SUMMER", promoProduct: orders.Natal}
	h, ui := newTestHandler(store)

	h.handleMessage(context.Background(), testMessage("/start promo_SUMMER"))

	if len(store.redeemed) != 1 || store.redeemed[0] != "SUMMER" {
		t.Fatalf("redeemed = %v, want the code from the link", store.redeemed)
	}
	got := ui.last(t)
	if !strings.Contains(got.Text, "Натальная карта") {
		t.Errorf("reply = %q, want the product name", got.Text)
	}
	// Тупика быть не должно: из ответа ведёт кнопка в каталог.
	if !hasButton(buttonsOf(got), navPrefix+screenCatalog) {
		t.Errorf("promo reply offers no way to the catalog: %#v", got.Rows)
	}
}

// Каждый отказ объясняется своими словами, иначе человек не поймёт, что делать.
func TestPromoRefusalsSpeakPlainly(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{ErrPromoUsed, "уже пользовался"},
		{ErrPromoExhausted, "разобрали"},
		{ErrPromoDisabled, "не действует"},
		{ErrPromoUnknown, "Такого промокода нет"},
	} {
		store := &fakeBirthStore{userID: 7, promoErr: tc.err}
		h, ui := newTestHandler(store)

		h.handleMessage(context.Background(), testMessage("/start promo_X"))

		if got := ui.last(t).Text; !strings.Contains(got, tc.want) {
			t.Errorf("%v explained as %q, want it to mention %q", tc.err, got, tc.want)
		}
	}
}

// Возврат, сделанный владельцем, не закрывает покупателю доступ.
func TestAdminRefundKeepsTheAccess(t *testing.T) {
	store := &fakeBirthStore{refundByAdmin: true}
	sender := &fakeSender{}
	h := &Handler{sender: sender, store: store}

	msg := testMessage("")
	msg.RefundedPayment = &telego.RefundedPayment{
		Currency:                "XTR",
		TotalAmount:             150,
		TelegramPaymentChargeID: "charge-2",
	}
	h.handleMessage(context.Background(), msg)

	if len(sender.sent) != 1 || strings.Contains(sender.sent[0], "закрыт") {
		t.Errorf("reply = %v, want a refund notice without the ban", sender.sent)
	}
}

// buttonsOf собирает кнопки экрана в один список.
func buttonsOf(s Screen) []MenuButton {
	var out []MenuButton
	for _, row := range s.Rows {
		out = append(out, row...)
	}
	return out
}

// Вторая карта заводится ради совместимости, поэтому диалог о ней ведётся
// про партнёра. Первая — про самого человека.
func TestSecondChartIsAskedAboutThePartner(t *testing.T) {
	ctx := context.Background()

	first, ui := newTestHandler(&fakeBirthStore{userID: 7})
	first.startBirth(ctx, testBuyer())
	if got := ui.last(t).Text; strings.Contains(got, "партнёра") {
		t.Errorf("first chart asked %q, want it to be about the user", got)
	}

	second, ui := newTestHandler(&fakeBirthStore{userID: 7, charts: []int64{1}})
	second.startBirth(ctx, testBuyer())
	if got := ui.last(t).Text; !strings.Contains(got, "партнёра") {
		t.Errorf("second chart asked %q, want it to be about the partner", got)
	}
}
