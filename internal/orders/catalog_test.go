package orders

import (
	"context"
	"os"
	"testing"

	"github.com/faustyu/astrologya/internal/store"
)

func TestCatalogMatchesTheSpec(t *testing.T) {
	want := map[string]struct {
		price   int
		partner bool
		pdf     bool
	}{
		TransitWeek:   {0, false, false},
		Question:      {349, false, false},
		ForecastMonth: {599, false, false},
		GoodDays:      {649, false, false},
		SubDaily:      {990, false, false},
		Natal:         {1490, false, true},
		Synastry:      {1990, true, true},
		ForecastYear:  {2490, false, true},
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

// Каталог в коде и таблица products обязаны совпадать: заказ ссылается на
// products внешним ключом, а цена в инвойсе берётся из кода — расхождение
// всплыло бы в бою, на вставке заказа или на списании звёзд.
//
// Сверяемся с базой после всех миграций, а не с текстом одной из них: цены
// правятся отдельной миграцией, и разбор SQL регулярками врал бы о них.
func TestCatalogMatchesTheDatabase(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; run tests inside Docker")
	}

	ctx := context.Background()
	st, err := store.New(ctx, dsn)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	rows, err := st.Products(ctx)
	if err != nil {
		t.Fatalf("products: %v", err)
	}

	inDB := make(map[string]store.Product, len(rows))
	for _, r := range rows {
		inDB[r.Code] = r
	}

	for _, p := range Catalog {
		r, ok := inDB[p.Code]
		if !ok {
			t.Errorf("%s: в каталоге есть, в базе нет — нужна миграция", p.Code)
			continue
		}
		if r.PriceStars != p.PriceStars {
			t.Errorf("%s: цена в базе %d, в каталоге %d", p.Code, r.PriceStars, p.PriceStars)
		}
		if r.RequiresPartner != p.RequiresPartner {
			t.Errorf("%s: requires_partner в базе %v, в каталоге %v",
				p.Code, r.RequiresPartner, p.RequiresPartner)
		}
		if r.DeliversPDF != p.DeliversPDF {
			t.Errorf("%s: delivers_pdf в базе %v, в каталоге %v",
				p.Code, r.DeliversPDF, p.DeliversPDF)
		}
		if !r.Active {
			t.Errorf("%s: товар показывается в меню, но в базе отключён", p.Code)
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

// Меню читается сверху вниз, поэтому лестница цен не должна проваливаться:
// товар дешевле предыдущего сбивает выбор.
func TestCatalogPricesOnlyGoUp(t *testing.T) {
	for i := 1; i < len(Catalog); i++ {
		if Catalog[i].PriceStars <= Catalog[i-1].PriceStars {
			t.Errorf("%s (%d ⭐) идёт после %s (%d ⭐)",
				Catalog[i].Code, Catalog[i].PriceStars,
				Catalog[i-1].Code, Catalog[i-1].PriceStars)
		}
	}
}
