package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// newUserWithBirth создаёт свежего пользователя и его карту рождения.
func newUserWithBirth(t *testing.T, s *Store) (userID, chartID int64) {
	t.Helper()
	ctx := context.Background()
	tgID := time.Now().UnixNano()

	userID, err := s.CreateUser(ctx, tgID, "orders", "Заказчик")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	chartID, err = s.SaveBirth(ctx, userID, Birth{
		UserID:      userID,
		BirthDate:   time.Date(1990, 5, 15, 0, 0, 0, 0, time.UTC),
		TimeUnknown: true,
		PlaceName:   "Москва",
		Lat:         55.7558,
		Lon:         37.6173,
		TZ:          "Europe/Moscow",
	})
	if err != nil {
		t.Fatalf("SaveBirth: %v", err)
	}
	return userID, chartID
}

func TestOrderLifecycle(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	orderID, err := s.CreateOrder(ctx, userID, "natal", OrderNew, &chartID, nil, "")
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}

	// Неоплаченный заказ в очередь не попадает.
	if inQueue(t, s, orderID) {
		t.Fatal("new order must not be queued before payment")
	}

	if err := s.MarkOrderPaid(ctx, orderID); err != nil {
		t.Fatalf("MarkOrderPaid: %v", err)
	}
	if !inQueue(t, s, orderID) {
		t.Fatal("paid order must be queued")
	}

	got, err := s.GetOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("GetOrder: %v", err)
	}
	if got.ProductCode != "natal" || got.Status != OrderPaid {
		t.Errorf("order = %#v", got)
	}
	if got.ChartID == nil || *got.ChartID != chartID {
		t.Errorf("chart id = %v, want %d", got.ChartID, chartID)
	}
	if got.TelegramID == 0 {
		t.Error("order must carry the owner telegram id")
	}

	if err := s.MarkOrderDelivered(ctx, orderID); err != nil {
		t.Fatalf("MarkOrderDelivered: %v", err)
	}
	if inQueue(t, s, orderID) {
		t.Fatal("delivered order must leave the queue")
	}
}

func TestMarkOrderFailedKeepsTheError(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	orderID, err := s.CreateOrder(ctx, userID, "question", OrderPaid, &chartID, nil, "Когда переезжать?")
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := s.MarkOrderFailed(ctx, orderID, errors.New("эфемериды упали")); err != nil {
		t.Fatalf("MarkOrderFailed: %v", err)
	}

	got, err := s.GetOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("GetOrder: %v", err)
	}
	if got.Status != OrderFailed {
		t.Errorf("status = %s, want %s", got.Status, OrderFailed)
	}
	if got.Payload != "Когда переезжать?" {
		t.Errorf("payload = %q", got.Payload)
	}
	if inQueue(t, s, orderID) {
		t.Error("failed order must not loop in the queue")
	}
}

func TestSavePaymentIsIdempotent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)

	orderID, err := s.CreateOrder(ctx, userID, "natal", OrderNew, &chartID, nil, "")
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}

	p := Payment{OrderID: orderID, UserID: userID, StarAmount: 150,
		ChargeID: "charge-" + time.Now().Format(time.RFC3339Nano)}
	if err := s.SavePayment(ctx, p); err != nil {
		t.Fatalf("SavePayment: %v", err)
	}
	// Telegram может прислать апдейт дважды — второй раз ничего не ломает.
	if err := s.SavePayment(ctx, p); err != nil {
		t.Fatalf("SavePayment twice: %v", err)
	}
}

func TestLatestBirthReturnsTheNewestChart(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, _ := newUserWithBirth(t, s)

	newer, err := s.SaveBirth(ctx, userID, Birth{
		UserID:      userID,
		BirthDate:   time.Date(1991, 6, 16, 0, 0, 0, 0, time.UTC),
		TimeUnknown: true,
		PlaceName:   "Казань",
		Lat:         55.79,
		Lon:         49.11,
		TZ:          "Europe/Moscow",
	})
	if err != nil {
		t.Fatalf("SaveBirth: %v", err)
	}

	got, err := s.LatestBirth(ctx, userID)
	if err != nil {
		t.Fatalf("LatestBirth: %v", err)
	}
	if got.ID != newer {
		t.Errorf("latest birth = %d, want %d", got.ID, newer)
	}
	if got.PlaceName != "Казань" {
		t.Errorf("place = %q, want Казань", got.PlaceName)
	}
}

func TestLatestBirthNotFound(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	userID, err := s.CreateUser(ctx, time.Now().UnixNano(), "empty", "Пустой")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := s.LatestBirth(ctx, userID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestMarkFreeTransitUsed(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	tgID := time.Now().UnixNano()

	userID, err := s.CreateUser(ctx, tgID, "free", "Халявщик")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := s.MarkFreeTransitUsed(ctx, userID); err != nil {
		t.Fatalf("MarkFreeTransitUsed: %v", err)
	}

	u, err := s.GetUserByTGID(ctx, tgID)
	if err != nil {
		t.Fatalf("GetUserByTGID: %v", err)
	}
	if !u.FreeTransitUsed {
		t.Error("free_transit_used = false, want true")
	}
}

// inQueue сообщает, видит ли очередь исполнения этот заказ.
func inQueue(t *testing.T, s *Store, orderID int64) bool {
	t.Helper()
	orders, err := s.PendingOrders(context.Background(), 100)
	if err != nil {
		t.Fatalf("PendingOrders: %v", err)
	}
	for _, o := range orders {
		if o.ID == orderID {
			return true
		}
	}
	return false
}

// Время рождения хранится в колонке TIME: проверяем, что оно и читается
// обратно — на этом пути стоит весь расчёт домов.
func TestLatestBirthReadsBackAKnownTime(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	userID, err := s.CreateUser(ctx, time.Now().UnixNano(), "timed", "Точный")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	at := time.Date(1990, 5, 15, 14, 30, 0, 0, time.UTC)
	if _, err := s.SaveBirth(ctx, userID, Birth{
		UserID:      userID,
		BirthDate:   time.Date(1990, 5, 15, 0, 0, 0, 0, time.UTC),
		BirthTime:   &at,
		TimeUnknown: false,
		PlaceName:   "Москва",
		Lat:         55.7558,
		Lon:         37.6173,
		TZ:          "Europe/Moscow",
	}); err != nil {
		t.Fatalf("SaveBirth: %v", err)
	}

	got, err := s.LatestBirth(ctx, userID)
	if err != nil {
		t.Fatalf("LatestBirth: %v", err)
	}
	if got.TimeUnknown {
		t.Error("time_unknown = true, want false")
	}
	if got.BirthTime == nil {
		t.Fatal("birth time was not read back")
	}
	if h, m := got.BirthTime.Hour(), got.BirthTime.Minute(); h != 14 || m != 30 {
		t.Errorf("birth time = %02d:%02d, want 14:30", h, m)
	}
}
