// Package orders описывает товары, очередь исполнения и доставку разборов.
package orders

// Коды товаров. Совпадают с таблицей products в миграции 0003.
const (
	TransitWeek   = "transit_week"
	Question      = "question"
	ForecastMonth = "forecast_month"
	Natal         = "natal"
	Synastry      = "synastry"
	SubDaily      = "sub_daily"
)

// Product — товар из каталога (спека §7).
type Product struct {
	Code        string
	Title       string
	Description string
	PriceStars  int
	// RequiresPartner — нужна вторая карта рождения.
	RequiresPartner bool
	// DeliversPDF — кроме сообщения отдаём PDF.
	DeliversPDF bool
	// NeedsQuestion — товар просит текст вопроса перед оплатой.
	NeedsQuestion bool
}

// IsFree — бесплатный товар не требует инвойса и уходит в очередь сразу.
func (p Product) IsFree() bool { return p.PriceStars == 0 }

// Deliverable — товар, который очередь умеет исполнить прямо сейчас.
// Подписка живёт по своим правилам и включается отдельно (фаза 5).
func (p Product) Deliverable() bool { return p.Code != SubDaily }

// Catalog — порядок важен: в таком виде товары показываются в меню.
var Catalog = []Product{
	{
		Code:        TransitWeek,
		Title:       "Транзиты на неделю",
		Description: "Что происходит именно с твоей картой ближайшие семь дней. Первый раз — бесплатно.",
		PriceStars:  0,
	},
	{
		Code:          Question,
		Title:         "Разовый вопрос",
		Description:   "Один конкретный вопрос — один разбор по твоей карте.",
		PriceStars:    75,
		NeedsQuestion: true,
	},
	{
		Code:        ForecastMonth,
		Title:       "Прогноз на месяц",
		Description: "Ключевые транзиты месяца с датами и тем, что с ними делать.",
		PriceStars:  100,
	},
	{
		Code:        Natal,
		Title:       "Натальная карта",
		Description: "Полный разбор карты рождения: планеты, дома, аспекты. С PDF.",
		PriceStars:  150,
		DeliversPDF: true,
	},
	{
		Code:            Synastry,
		Title:           "Совместимость",
		Description:     "Синастрия двух карт: где легко, где искрит. С PDF.",
		PriceStars:      200,
		RequiresPartner: true,
		DeliversPDF:     true,
	},
	{
		Code:        SubDaily,
		Title:       "Личный гороскоп каждое утро",
		Description: "30 дней личного прогноза в 09:00 по твоей карте.",
		PriceStars:  250,
	},
}

// ByCode находит товар в каталоге.
func ByCode(code string) (Product, bool) {
	for _, p := range Catalog {
		if p.Code == code {
			return p, true
		}
	}
	return Product{}, false
}
