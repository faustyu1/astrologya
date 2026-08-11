// Package orders описывает товары, очередь исполнения и доставку разборов.
package orders

// Коды товаров. Совпадают с таблицей products в миграции 0003.
const (
	TransitWeek   = "transit_week"
	Question      = "question"
	ForecastMonth = "forecast_month"
	GoodDays      = "good_days"
	Natal         = "natal"
	Synastry      = "synastry"
	SubDaily      = "sub_daily"
	ForecastYear  = "forecast_year"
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

// Catalog — порядок важен: в таком виде товары показываются в меню.
// Он же задаёт лестницу цен — от бесплатного крючка к большим разборам,
// поэтому ступеньки идут по возрастанию без провалов.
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
		Description:   "Спрашиваешь о своём — отвечаю по твоей карте и транзитам, со сроками.",
		PriceStars:    99,
		NeedsQuestion: true,
	},
	{
		Code:        ForecastMonth,
		Title:       "Прогноз на месяц",
		Description: "Тридцать дней вперёд: ключевые даты, работа, отношения, ресурс.",
		PriceStars:  179,
	},
	{
		Code:        GoodDays,
		Title:       "Удачные даты",
		Description: "Календарь на месяц: когда начинать и подписывать, а когда лучше подождать.",
		PriceStars:  199,
	},
	{
		Code:        Natal,
		Title:       "Натальная карта",
		Description: "Полный разбор карты рождения: характер, опоры, сильные стороны, точки роста. С PDF.",
		PriceStars:  249,
		DeliversPDF: true,
	},
	{
		Code:            Synastry,
		Title:           "Совместимость",
		Description:     "Две карты рядом: что притягивает, где искрит и о чём договариваться. С PDF.",
		PriceStars:      299,
		RequiresPartner: true,
		DeliversPDF:     true,
	},
	{
		Code:        SubDaily,
		Title:       "Личный гороскоп каждое утро",
		Description: "Тридцать дней подряд — твой день в 09:00, по твоей карте, а не по знаку.",
		PriceStars:  349,
	},
	{
		Code:        ForecastYear,
		Title:       "Год впереди",
		Description: "Двенадцать месяцев крупными мазками: периоды подъёма, проверки на прочность, даты поворотов. С PDF.",
		PriceStars:  449,
		DeliversPDF: true,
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
