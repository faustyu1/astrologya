package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
)

func TestStartMessageMentionsChannel(t *testing.T) {
	got := StartMessage("@astrologyanescam")

	if !strings.Contains(got, "@astrologyanescam") {
		t.Errorf("start message must name the channel:\n%s", got)
	}
	// Обещание «на реальных данных» — единственное, что отличает канал от
	// сотни других, поэтому в приветствии оно должно быть.
	if !strings.Contains(got, "реальным положениям планет") {
		t.Errorf("start message must state that the data is computed:\n%s", got)
	}
	if n := len([]rune(got)); n > 1024 {
		t.Errorf("start message is %d runes; keep it short", n)
	}
}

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
	banned     bool
	userID     int64
	refunded   []string
	refundErr  error
	referrals  [][2]int64
	referalErr error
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

func (f *fakeBirthStore) DeleteUser(context.Context, int64) error { return nil }

func (f *fakeBirthStore) IsBanned(context.Context, int64) (bool, error) { return f.banned, nil }

func (f *fakeBirthStore) LinkReferral(_ context.Context, inviterID, inviteeID int64) error {
	f.referrals = append(f.referrals, [2]int64{inviterID, inviteeID})
	return f.referalErr
}

func (f *fakeBirthStore) RefundPayment(_ context.Context, chargeID string) (int64, error) {
	f.refunded = append(f.refunded, chargeID)
	return f.userID, f.refundErr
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
	h := &Handler{sender: sender, channel: "@c", store: store,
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
	h := &Handler{sender: &fakeSender{}, channel: "@c", store: store}

	h.handleMessage(context.Background(), testMessage("/start ref_3"))

	if len(store.referrals) != 1 {
		t.Fatalf("referrals = %v, want one link", store.referrals)
	}
	if store.referrals[0] != [2]int64{3, 7} {
		t.Errorf("link = %v, want inviter 3 and invitee 7", store.referrals[0])
	}
}

func TestInviteMessageCarriesTheLink(t *testing.T) {
	h := &Handler{sender: &fakeSender{}, store: &fakeBirthStore{userID: 7}, botUser: "@astro_bot"}

	got := h.inviteMessage(context.Background(), testMessage("/invite"))
	if !strings.Contains(got, "https://t.me/astro_bot?start=ref_7") {
		t.Errorf("invite message = %q, want the deep link", got)
	}
}
