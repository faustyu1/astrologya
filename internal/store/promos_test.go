package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// newPromo заводит код со случайным именем: тесты делят одну базу.
func newPromo(t *testing.T, s *Store, product string, maxUses int) Promo {
	t.Helper()
	code := "TEST-" + time.Now().Format("150405.000000000")
	p, err := s.CreatePromo(context.Background(), code, product, maxUses)
	if err != nil {
		t.Fatalf("CreatePromo: %v", err)
	}
	return p
}

func TestPromoGrantsTheProductCredit(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	promo := newPromo(t, s, "natal", 0)
	userID, _ := newUser(t, s, "promo-user")

	got, err := s.RedeemPromo(ctx, promo.Code, userID)
	if err != nil {
		t.Fatalf("RedeemPromo: %v", err)
	}
	if got.ProductCode != "natal" {
		t.Errorf("product = %q, want natal", got.ProductCode)
	}

	credits, err := s.Credits(ctx, userID)
	if err != nil {
		t.Fatalf("Credits: %v", err)
	}
	if credits["natal"] != 1 {
		t.Fatalf("credits = %v, want one natal chart", credits)
	}
}

// Регистр и пробелы в ссылке не должны решать, сработает код или нет.
func TestPromoCodeIsCaseInsensitive(t *testing.T) {
	s := testStore(t)
	promo := newPromo(t, s, "natal", 0)
	userID, _ := newUser(t, s, "promo-case")

	if _, err := s.RedeemPromo(context.Background(), " "+lower(promo.Code)+" ", userID); err != nil {
		t.Fatalf("RedeemPromo: %v", err)
	}
}

func TestPromoWorksOncePerPerson(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	promo := newPromo(t, s, "natal", 0)
	userID, _ := newUser(t, s, "promo-twice")

	if _, err := s.RedeemPromo(ctx, promo.Code, userID); err != nil {
		t.Fatalf("first RedeemPromo: %v", err)
	}
	if _, err := s.RedeemPromo(ctx, promo.Code, userID); !errors.Is(err, ErrPromoUsed) {
		t.Fatalf("second err = %v, want ErrPromoUsed", err)
	}

	credits, _ := s.Credits(ctx, userID)
	if credits["natal"] != 1 {
		t.Errorf("credits = %v, want the second attempt to grant nothing", credits)
	}
}

func TestPromoRunsOutAtTheLimit(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	promo := newPromo(t, s, "natal", 1)

	first, _ := newUser(t, s, "promo-first")
	if _, err := s.RedeemPromo(ctx, promo.Code, first); err != nil {
		t.Fatalf("RedeemPromo: %v", err)
	}

	second, _ := newUser(t, s, "promo-second")
	if _, err := s.RedeemPromo(ctx, promo.Code, second); !errors.Is(err, ErrPromoExhausted) {
		t.Fatalf("err = %v, want ErrPromoExhausted", err)
	}
}

func TestDisabledAndUnknownPromo(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	promo := newPromo(t, s, "natal", 0)
	userID, _ := newUser(t, s, "promo-off")

	if err := s.SetPromoActive(ctx, promo.Code, false); err != nil {
		t.Fatalf("SetPromoActive: %v", err)
	}
	if _, err := s.RedeemPromo(ctx, promo.Code, userID); !errors.Is(err, ErrPromoDisabled) {
		t.Fatalf("err = %v, want ErrPromoDisabled", err)
	}
	if _, err := s.RedeemPromo(ctx, "NO-SUCH-CODE", userID); !errors.Is(err, ErrPromoUnknown) {
		t.Fatalf("err = %v, want ErrPromoUnknown", err)
	}
}

func TestPromoCodeIsNotReused(t *testing.T) {
	s := testStore(t)
	promo := newPromo(t, s, "natal", 0)

	if _, err := s.CreatePromo(context.Background(), promo.Code, "synastry", 5); !errors.Is(err, ErrPromoExists) {
		t.Fatalf("err = %v, want ErrPromoExists", err)
	}
}

func lower(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= 'A' && r <= 'Z' {
			out[i] = r + ('a' - 'A')
		}
	}
	return string(out)
}
