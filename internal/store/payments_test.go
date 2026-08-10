package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// newPaidOrder создаёт оплаченный заказ вместе с платежом.
func newPaidOrder(t *testing.T, s *Store, userID, chartID int64, stars int) PaymentInfo {
	t.Helper()
	ctx := context.Background()

	orderID, err := s.CreateOrder(ctx, userID, "natal", OrderPaid, &chartID, nil, "")
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	charge := "charge-" + time.Now().Format(time.RFC3339Nano)
	if err := s.SavePayment(ctx, Payment{OrderID: orderID, UserID: userID,
		ChargeID: charge, StarAmount: stars}); err != nil {
		t.Fatalf("SavePayment: %v", err)
	}

	payments, err := s.RecentPayments(ctx, 50, 0)
	if err != nil {
		t.Fatalf("RecentPayments: %v", err)
	}
	for _, p := range payments {
		if p.ChargeID == charge {
			return p
		}
	}
	t.Fatalf("payment %s not found among the recent ones", charge)
	return PaymentInfo{}
}

// Возврат из админки не должен закрывать человеку доступ: служебное
// сообщение о нём приходит боту так же, как о возврате по просьбе покупателя.
func TestAdminRefundDoesNotBanTheBuyer(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)
	payment := newPaidOrder(t, s, userID, chartID, 150)

	if _, err := s.MarkPaymentRefunded(ctx, payment.ID, RefundByAdmin); err != nil {
		t.Fatalf("MarkPaymentRefunded: %v", err)
	}

	// Так это выглядит со стороны апдейта от Telegram.
	got, err := s.RefundPayment(ctx, payment.ChargeID)
	if err != nil {
		t.Fatalf("RefundPayment: %v", err)
	}
	if !got.ByAdmin {
		t.Fatal("the refund started by the admin must be recognised as such")
	}

	var banned bool
	if err := s.pool.QueryRow(ctx,
		`SELECT is_banned FROM users WHERE id = $1`, userID).Scan(&banned); err != nil {
		t.Fatalf("reading the ban flag: %v", err)
	}
	if banned {
		t.Error("a refund of our own will must not close the access")
	}
}

// Заказ, за который вернули звёзды, не должен считаться дальше.
func TestRefundTakesTheOrderOutOfTheQueue(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)
	payment := newPaidOrder(t, s, userID, chartID, 150)

	if _, err := s.MarkPaymentRefunded(ctx, payment.ID, RefundByAdmin); err != nil {
		t.Fatalf("MarkPaymentRefunded: %v", err)
	}
	order, err := s.GetOrder(ctx, payment.OrderID)
	if err != nil {
		t.Fatalf("GetOrder: %v", err)
	}
	if order.Status != OrderFailed {
		t.Errorf("order status = %q, want it off the queue", order.Status)
	}

	// Bot API отказал — платёж и заказ возвращаются как были.
	if err := s.RestorePayment(ctx, payment.ID); err != nil {
		t.Fatalf("RestorePayment: %v", err)
	}
	restored, err := s.GetPaymentByID(ctx, payment.ID)
	if err != nil {
		t.Fatalf("GetPaymentByID: %v", err)
	}
	if restored.Refunded() {
		t.Error("a failed refund must not leave the payment marked")
	}
	order, err = s.GetOrder(ctx, payment.OrderID)
	if err != nil {
		t.Fatalf("GetOrder: %v", err)
	}
	if order.Status != OrderPaid {
		t.Errorf("order status = %q, want it back in the queue", order.Status)
	}
}

func TestSecondRefundOfTheSamePayment(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	userID, chartID := newUserWithBirth(t, s)
	payment := newPaidOrder(t, s, userID, chartID, 150)

	if _, err := s.MarkPaymentRefunded(ctx, payment.ID, RefundByAdmin); err != nil {
		t.Fatalf("MarkPaymentRefunded: %v", err)
	}
	if _, err := s.MarkPaymentRefunded(ctx, payment.ID, RefundByAdmin); !errors.Is(err, ErrAlreadyRefunded) {
		t.Fatalf("err = %v, want ErrAlreadyRefunded", err)
	}
}
