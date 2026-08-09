package orders

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestCatalogMatchesTheSpec(t *testing.T) {
	want := map[string]struct {
		price   int
		partner bool
		pdf     bool
	}{
		TransitWeek:   {0, false, false},
		Question:      {75, false, false},
		ForecastMonth: {100, false, false},
		Natal:         {150, false, true},
		Synastry:      {200, true, true},
		SubDaily:      {250, false, false},
	}

	if len(Catalog) != len(want) {
		t.Fatalf("catalog has %d products, want %d", len(Catalog), len(want))
	}
	for _, p := range Catalog {
		w, ok := want[p.Code]
		if !ok {
			t.Errorf("unexpected product %q", p.Code)
			continue
		}
		if p.PriceStars != w.price {
			t.Errorf("%s price = %d, want %d", p.Code, p.PriceStars, w.price)
		}
		if p.RequiresPartner != w.partner {
			t.Errorf("%s requires partner = %v, want %v", p.Code, p.RequiresPartner, w.partner)
		}
		if p.DeliversPDF != w.pdf {
			t.Errorf("%s delivers pdf = %v, want %v", p.Code, p.DeliversPDF, w.pdf)
		}
		if p.Title == "" || p.Description == "" {
			t.Errorf("%s: title and description must be filled", p.Code)
		}
	}
}

// Каталог в коде и таблица products в миграции обязаны совпадать: заказ
// ссылается на products по внешнему ключу, расхождение всплыло бы только
// в бою при вставке заказа.
func TestCatalogMatchesTheMigration(t *testing.T) {
	raw, err := os.ReadFile("../store/migrations/0003_orders.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}

	row := regexp.MustCompile(`\('([a-z_]+)',\s*'([^']*)',\s*(\d+),\s*(true|false),\s*(true|false)\)`)
	matches := row.FindAllStringSubmatch(string(raw), -1)
	if len(matches) != len(Catalog) {
		t.Fatalf("migration seeds %d products, catalog has %d", len(matches), len(Catalog))
	}

	for _, m := range matches {
		p, ok := ByCode(m[1])
		if !ok {
			t.Errorf("migration seeds %q, missing from the catalog", m[1])
			continue
		}
		price, err := strconv.Atoi(m[3])
		if err != nil {
			t.Fatalf("price %q: %v", m[3], err)
		}
		if p.PriceStars != price {
			t.Errorf("%s: migration price %d, catalog %d", p.Code, price, p.PriceStars)
		}
		if got := m[4] == "true"; p.RequiresPartner != got {
			t.Errorf("%s: migration requires_partner %v, catalog %v", p.Code, got, p.RequiresPartner)
		}
		if got := m[5] == "true"; p.DeliversPDF != got {
			t.Errorf("%s: migration delivers_pdf %v, catalog %v", p.Code, got, p.DeliversPDF)
		}
		if title := strings.TrimSpace(m[2]); title == "" {
			t.Errorf("%s: empty title in the migration", p.Code)
		}
	}
}

func TestByCodeUnknownProduct(t *testing.T) {
	if _, ok := ByCode("no_such_product"); ok {
		t.Fatal("unknown product resolved")
	}
}

func TestOnlyTransitWeekIsFree(t *testing.T) {
	for _, p := range Catalog {
		if p.IsFree() != (p.Code == TransitWeek) {
			t.Errorf("%s: IsFree = %v", p.Code, p.IsFree())
		}
	}
}
