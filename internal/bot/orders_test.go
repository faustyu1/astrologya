package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/faustyu/astrologya/internal/orders"
	"github.com/faustyu/astrologya/internal/store"
)

type createdOrder struct {
	userID   int64
	code     string
	status   string
	chartID  *int64
	partner  *int64
	payload  string
	returned int64
}

type fakeOrderStore struct {
	userID     int64
	charts     []int64
	freeUsed   bool
	created    []createdOrder
	paid       []int64
	payments   int
	freeMarked []int64
	orderOwner map[int64]string
	// referrals: кого наградили и была ли выдана карта.
	inviterTgID int64
	grantCredit bool
	rewarded    []int64
	// credits — бесплатные товары по кодам: промокод и награда за друзей.
	credits     map[string]int
	creditsUsed int
}

func (f *fakeOrderStore) RewardReferral(_ context.Context, inviteeUserID int64) (int64, bool, error) {
	f.rewarded = append(f.rewarded, inviteeUserID)
	return f.inviterTgID, f.grantCredit, nil
}

func (f *fakeOrderStore) UseCredit(_ context.Context, _ int64, productCode string) (bool, error) {
	if f.credits[productCode] <= 0 {
		return false, nil
	}
	f.credits[productCode]--
	f.creditsUsed++
	return true, nil
}

func (f *fakeOrderStore) Credits(context.Context, int64) (map[string]int, error) {
	return f.credits, nil
}

func (f *fakeOrderStore) EnsureUser(context.Context, int64, string, string) (int64, error) {
	if f.userID == 0 {
		f.userID = 42
	}
	return f.userID, nil
}

func (f *fakeOrderStore) LatestCharts(_ context.Context, _ int64, limit int) ([]int64, error) {
	if len(f.charts) > limit {
		return f.charts[:limit], nil
	}
	return f.charts, nil
}

func (f *fakeOrderStore) FreeTransitUsed(context.Context, int64) (bool, error) {
	return f.freeUsed, nil
}

func (f *fakeOrderStore) CreateOrder(_ context.Context, userID int64, code, status string,
	chartID, partnerChartID *int64, payload string,
) (int64, error) {
	id := int64(len(f.created) + 1)
	f.created = append(f.created, createdOrder{userID, code, status, chartID, partnerChartID, payload, id})
	if f.orderOwner == nil {
		f.orderOwner = map[int64]string{}
	}
	f.orderOwner[id] = code
	return id, nil
}

func (f *fakeOrderStore) MarkOrderPaid(_ context.Context, id int64) error {
	f.paid = append(f.paid, id)
	return nil
}

func (f *fakeOrderStore) MarkFreeTransitUsed(_ context.Context, userID int64) error {
	f.freeMarked = append(f.freeMarked, userID)
	return nil
}

func (f *fakeOrderStore) SavePayment(context.Context, int64, int64, string, int) error {
	f.payments++
	return nil
}

func (f *fakeOrderStore) OrderUser(_ context.Context, orderID int64) (int64, string, error) {
	code, ok := f.orderOwner[orderID]
	if !ok {
		return 0, "", store.ErrNotFound
	}
	return f.userID, code, nil
}

type invoice struct {
	chatID  int64
	title   string
	payload string
	stars   int
}

type fakeUI struct {
	screens     []Screen
	invoices    []invoice
	preCheckout []bool
	preMessage  string
	nextID      int
	sends       int
	edits       int
}

func (u *fakeUI) SendScreen(_ context.Context, _ int64, s Screen) (int, error) {
	u.screens = append(u.screens, s)
	u.sends++
	u.nextID++
	return u.nextID, nil
}

func (u *fakeUI) EditScreen(_ context.Context, _ int64, _ int, s Screen) error {
	u.screens = append(u.screens, s)
	u.edits++
	return nil
}

// last возвращает последний показанный экран.
func (u *fakeUI) last(t *testing.T) Screen {
	t.Helper()
	if len(u.screens) == 0 {
		t.Fatal("no screen was shown")
	}
	return u.screens[len(u.screens)-1]
}

// buttons собирает все кнопки последнего экрана в один список.
func (u *fakeUI) buttons() []MenuButton {
	if len(u.screens) == 0 {
		return nil
	}
	var out []MenuButton
	for _, row := range u.screens[len(u.screens)-1].Rows {
		out = append(out, row...)
	}
	return out
}

func (u *fakeUI) SendInvoice(_ context.Context, chatID int64, title, _, payload string, stars int) error {
	u.invoices = append(u.invoices, invoice{chatID, title, payload, stars})
	return nil
}

func (u *fakeUI) AnswerPreCheckout(_ context.Context, _ string, ok bool, message string) error {
	u.preCheckout = append(u.preCheckout, ok)
	if !ok {
		u.preMessage = message
	}
	return nil
}

func (u *fakeUI) AnswerCallback(context.Context, string) error { return nil }

// hasButton ищет среди кнопок ту, что ведёт по нужному адресу.
func hasButton(buttons []MenuButton, data string) bool {
	for _, b := range buttons {
		if b.Data == data {
			return true
		}
	}
	return false
}

func testBuyer() Buyer {
	return Buyer{TelegramID: 555, ChatID: 555, Username: "alice", FirstName: "Алиса"}
}

func newFlow(t *testing.T, st *fakeOrderStore) (*OrderFlow, *fakeUI, *fakeSender) {
	t.Helper()
	ui := &fakeUI{}
	sender := &fakeSender{}
	return NewOrderFlow(st, ui, sender), ui, sender
}

func TestMenuOffersTheWholeCatalog(t *testing.T) {
	flow, ui, _ := newFlow(t, &fakeOrderStore{})

	if err := flow.ShowMenu(context.Background(), testBuyer()); err != nil {
		t.Fatalf("ShowMenu: %v", err)
	}
	if len(ui.screens) != 1 {
		t.Fatalf("screens = %d, want 1", len(ui.screens))
	}

	buttons := ui.buttons()
	// Каждый товар плюс кнопка возврата: из каталога должен быть выход.
	if len(buttons) != len(orders.Catalog)+1 {
		t.Fatalf("buttons = %d, want %d", len(buttons), len(orders.Catalog)+1)
	}
	for _, b := range buttons[:len(orders.Catalog)] {
		if !strings.HasPrefix(b.Data, callbackPrefix) {
			t.Errorf("button data = %q, want the callback prefix", b.Data)
		}
	}
	if back := buttons[len(buttons)-1]; back.Data != navPrefix+screenMain {
		t.Errorf("last button = %q, want a way back to the main screen", back.Data)
	}
}

func TestSelectAsksForBirthDataFirst(t *testing.T) {
	st := &fakeOrderStore{} // карт рождения нет
	flow, ui, _ := newFlow(t, st)

	if err := flow.Select(context.Background(), testBuyer(), orders.Natal); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(ui.invoices) != 0 {
		t.Error("invoice must not be sent before the birth chart exists")
	}
	// Ответ обязан вести дальше кнопкой: команду человек искать не должен.
	if !hasButton(ui.buttons(), navPrefix+screenBirthNew) {
		t.Fatalf("reply offers no way to enter the birth data: %#v", ui.buttons())
	}
	if len(st.created) != 0 {
		t.Error("no order may be created without a chart")
	}
}

func TestResumeReturnsToTheChosenProduct(t *testing.T) {
	st := &fakeOrderStore{}
	flow, ui, _ := newFlow(t, st)
	ctx := context.Background()

	if err := flow.Select(ctx, testBuyer(), orders.Natal); err != nil {
		t.Fatalf("Select: %v", err)
	}
	// Данные рождения появились — возвращаемся к товару сами.
	st.charts = []int64{7}
	if err := flow.Resume(ctx, testBuyer()); err != nil {
		t.Fatalf("Resume: %v", err)
	}

	if len(ui.invoices) != 1 {
		t.Fatalf("invoices = %d, want 1", len(ui.invoices))
	}
	// Цену берём из каталога: пересмотр прайса не должен ронять тест потока.
	natal, _ := orders.ByCode(orders.Natal)
	if ui.invoices[0].stars != natal.PriceStars {
		t.Errorf("stars = %d, want %d", ui.invoices[0].stars, natal.PriceStars)
	}
	if len(st.created) != 1 || st.created[0].status != "new" {
		t.Errorf("order = %#v, want a single unpaid order", st.created)
	}
}

func TestFreeProductGoesStraightToTheQueue(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}}
	flow, ui, sender := newFlow(t, st)

	if err := flow.Select(context.Background(), testBuyer(), orders.TransitWeek); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(ui.invoices) != 0 {
		t.Error("free product must not raise an invoice")
	}
	if len(st.created) != 1 || st.created[0].status != "paid" {
		t.Fatalf("order = %#v, want one already-paid order", st.created)
	}
	if len(st.freeMarked) != 1 {
		t.Error("the free slot must be marked as used")
	}
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0], "Считаю карту") {
		t.Errorf("reply = %v, want the waiting notice", sender.sent)
	}
}

func TestFreeProductIsGivenOnlyOnce(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}, freeUsed: true}
	flow, ui, _ := newFlow(t, st)

	if err := flow.Select(context.Background(), testBuyer(), orders.TransitWeek); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(st.created) != 0 {
		t.Fatalf("second free order created: %#v", st.created)
	}
	if got := ui.last(t).Text; !strings.Contains(got, "уже был") {
		t.Errorf("reply = %q, want an explanation", got)
	}
}

func TestSynastryNeedsTwoCharts(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}}
	flow, ui, _ := newFlow(t, st)

	if err := flow.Select(context.Background(), testBuyer(), orders.Synastry); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(ui.invoices) != 0 {
		t.Error("invoice must wait for the partner chart")
	}
	if got := ui.last(t).Text; !strings.Contains(got, "второго человека") {
		t.Errorf("reply = %q, want a request for the partner data", got)
	}

	st.charts = []int64{8, 7}
	if err := flow.Select(context.Background(), testBuyer(), orders.Synastry); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(st.created) != 1 {
		t.Fatalf("orders = %#v, want one", st.created)
	}
	got := st.created[0]
	if got.chartID == nil || *got.chartID != 8 {
		t.Errorf("chart = %v, want the newest chart 8", got.chartID)
	}
	if got.partner == nil || *got.partner != 7 {
		t.Errorf("partner chart = %v, want 7", got.partner)
	}
}

func TestQuestionProductCollectsTheQuestionBeforeCharging(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}}
	flow, ui, sender := newFlow(t, st)
	ctx := context.Background()

	if err := flow.Select(ctx, testBuyer(), orders.Question); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(ui.invoices) != 0 {
		t.Fatal("invoice must not precede the question")
	}
	if !strings.Contains(sender.sent[0], "вопрос") {
		t.Errorf("reply = %q, want a request for the question", sender.sent[0])
	}

	handled, err := flow.Question(ctx, testBuyer(), "Когда лучше менять работу?")
	if err != nil {
		t.Fatalf("Question: %v", err)
	}
	if !handled {
		t.Fatal("the message must be treated as the question")
	}
	if len(st.created) != 1 || st.created[0].payload != "Когда лучше менять работу?" {
		t.Fatalf("order = %#v, want the question in the payload", st.created)
	}
	question, _ := orders.ByCode(orders.Question)
	if len(ui.invoices) != 1 || ui.invoices[0].stars != question.PriceStars {
		t.Errorf("invoices = %#v, want one for %d stars", ui.invoices, question.PriceStars)
	}
}

func TestQuestionIgnoresMessagesFromPeopleWhoOrderedNothing(t *testing.T) {
	flow, _, _ := newFlow(t, &fakeOrderStore{charts: []int64{7}})

	handled, err := flow.Question(context.Background(), testBuyer(), "просто сообщение")
	if err != nil {
		t.Fatalf("Question: %v", err)
	}
	if handled {
		t.Fatal("a random message must not be swallowed as a question")
	}
}

func TestPaymentQueuesTheOrder(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}}
	flow, ui, sender := newFlow(t, st)
	ctx := context.Background()

	if err := flow.Select(ctx, testBuyer(), orders.Natal); err != nil {
		t.Fatalf("Select: %v", err)
	}
	payload := ui.invoices[0].payload

	if err := flow.PreCheckout(ctx, "q1", payload); err != nil {
		t.Fatalf("PreCheckout: %v", err)
	}
	if len(ui.preCheckout) != 1 || !ui.preCheckout[0] {
		t.Fatalf("pre-checkout = %v, want approval", ui.preCheckout)
	}

	paidStars, _ := orders.ByCode(orders.Natal)
	if err := flow.Paid(ctx, testBuyer(), payload, "charge-1", paidStars.PriceStars); err != nil {
		t.Fatalf("Paid: %v", err)
	}
	if st.payments != 1 {
		t.Errorf("payments = %d, want 1", st.payments)
	}
	if len(st.paid) != 1 {
		t.Errorf("paid orders = %v, want one", st.paid)
	}
	if len(sender.sent) == 0 || !strings.Contains(sender.sent[len(sender.sent)-1], "Считаю карту") {
		t.Errorf("last reply = %v, want the waiting notice", sender.sent)
	}
}

func TestPreCheckoutRejectsUnknownOrders(t *testing.T) {
	flow, ui, _ := newFlow(t, &fakeOrderStore{})

	if err := flow.PreCheckout(context.Background(), "q1", "order:999"); err != nil {
		t.Fatalf("PreCheckout: %v", err)
	}
	if len(ui.preCheckout) != 1 || ui.preCheckout[0] {
		t.Fatalf("pre-checkout = %v, want rejection", ui.preCheckout)
	}
	if ui.preMessage == "" {
		t.Error("rejection must explain itself to the buyer")
	}
}

func TestPreCheckoutRejectsGarbagePayload(t *testing.T) {
	flow, ui, _ := newFlow(t, &fakeOrderStore{})

	if err := flow.PreCheckout(context.Background(), "q1", "что-то не то"); err != nil {
		t.Fatalf("PreCheckout: %v", err)
	}
	if ui.preCheckout[0] {
		t.Fatal("garbage payload must not be approved")
	}
}

func TestFreeNatalCreditSkipsTheInvoice(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}, credits: map[string]int{orders.Natal: 1}}
	flow, ui, sender := newFlow(t, st)

	if err := flow.Select(context.Background(), testBuyer(), orders.Natal); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(ui.invoices) != 0 {
		t.Fatal("an earned chart must not be charged for")
	}
	if len(st.created) != 1 || st.created[0].status != "paid" {
		t.Fatalf("order = %#v, want one already-paid order", st.created)
	}
	if st.creditsUsed != 1 {
		t.Errorf("credits used = %d, want 1", st.creditsUsed)
	}
	if len(sender.sent) == 0 || !strings.Contains(sender.sent[0], "бесплатный") {
		t.Errorf("reply = %v, want an explanation of the free chart", sender.sent)
	}
}

func TestSecondNatalOrderIsChargedAgain(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}, credits: map[string]int{orders.Natal: 1}}
	flow, ui, _ := newFlow(t, st)
	ctx := context.Background()

	if err := flow.Select(ctx, testBuyer(), orders.Natal); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if err := flow.Select(ctx, testBuyer(), orders.Natal); err != nil {
		t.Fatalf("second Select: %v", err)
	}
	if len(ui.invoices) != 1 {
		t.Fatalf("invoices = %d, want 1 after the credit is spent", len(ui.invoices))
	}
}

// Первый заказ приглашённого засчитывается пригласившему.
func TestFirstOrderRewardsTheInviter(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}, inviterTgID: 777, grantCredit: true}
	flow, _, sender := newFlow(t, st)

	if err := flow.Select(context.Background(), testBuyer(), orders.TransitWeek); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(st.rewarded) != 1 {
		t.Fatalf("rewarded = %v, want the buyer counted once", st.rewarded)
	}
	if len(sender.sent) != 2 {
		t.Fatalf("messages = %d, want one to the buyer and one to the inviter", len(sender.sent))
	}
	if !strings.Contains(sender.sent[0], "натальная карта теперь бесплатна") {
		t.Errorf("inviter notice = %q", sender.sent[0])
	}
}

func TestOrderWithoutInviterNotifiesNobody(t *testing.T) {
	st := &fakeOrderStore{charts: []int64{7}} // inviterTgID = 0
	flow, _, sender := newFlow(t, st)

	if err := flow.Select(context.Background(), testBuyer(), orders.TransitWeek); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("messages = %d, want only the buyer notice", len(sender.sent))
	}
}
