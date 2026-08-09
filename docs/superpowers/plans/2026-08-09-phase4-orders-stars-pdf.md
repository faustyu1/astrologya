# Фаза 4: товары, Telegram Stars, очередь исполнения, доставка, PDF — план реализации

**Goal:** Пользователь выбирает товар, платит звёздами (или получает бесплатный первый прогноз), заказ становится в очередь, исполняется воркером (расчёт карты → LLM → рендер) и доставляется в ЛС текстом, а дорогие товары — ещё и PDF.

**Architecture:** Новый пакет `internal/orders` — каталог товаров, воркер очереди и доставка. Расчётная часть (`TransitsTo`, `Synastry`) уезжает в `astro`, тексты — в `content` через общий формат разбора, PDF — в `render`. `bot` отвечает только за Telegram: меню, инвойс, pre-checkout, `successful_payment`. Заказ живёт в БД, поэтому рестарт процесса его не теряет.

**Tech Stack:** Go 1.26, pgx/v5, telego (SendInvoice/AnswerPreCheckoutQuery, валюта `XTR`), `github.com/go-pdf/fpdf` со встроенным DejaVu (кириллица).

Спека: [`docs/superpowers/specs/2026-08-07-astrology-bot-design.md`](../specs/2026-08-07-astrology-bot-design.md) §7, §9.

## Global Constraints

- Тесты только в Docker (`docker compose run --rm dev go test ./...`), коммиты по задачам на английском.
- Внешние сервисы в тестах не вызываются; Telegram — через подменяемые интерфейсы.
- Границы пакетов прежние: `astro` не знает про LLM и Telegram, `render` не знает про БД.

**Каталог (спека §7):**

| Код | Цена | Требует | PDF |
|---|---|---|---|
| `transit_week` | бесплатно, 1 раз | карта | нет |
| `question` | 75 ⭐ | карта | нет |
| `forecast_month` | 100 ⭐ | карта | нет |
| `natal` | 150 ⭐ | карта | да |
| `synastry` | 200 ⭐ | 2 карты | да |
| `sub_daily` | 250 ⭐ | карта | нет (фаза 5) |

## Файловая структура

| Файл | Ответственность |
|---|---|
| `internal/astro/transits.go` | `TransitsTo`, `Synastry` |
| `internal/store/migrations/0003_orders.sql` | products, orders, payments |
| `internal/store/orders.go` | репозиторий заказов и платежей |
| `internal/orders/catalog.go` | каталог товаров |
| `internal/orders/worker.go` | очередь исполнения и доставка |
| `internal/content/analysis.go` | промпты и генерация разборов |
| `internal/render/analysis.go` | HTML-рендер разбора |
| `internal/render/pdf.go` | PDF со встроенным кириллическим шрифтом |
| `internal/render/fonts/` | DejaVuSans.ttf, DejaVuSans-Bold.ttf |
| `internal/bot/orders.go` | меню товаров, инвойс, pre-checkout, оплата |

---

### Task 1: astro — транзиты и синастрия

**Files:** Create `internal/astro/transits.go`, `internal/astro/transits_test.go`

- `func (e *Ephemeris) TransitsTo(n NatalChart, from, to time.Time) ([]Aspect, error)` — шаг по суткам, аспекты транзитных тел к натальным долготам; для каждой пары остаётся самый точный проход, `Exact` — момент максимального сближения внутри окна.
- `func Synastry(a, b NatalChart) []Aspect` — чистая функция, аспекты тел A к телам B.
- Соглашение: `Aspect.A` — транзитное/первое тело, `Aspect.B` — натальное/второе.

- [ ] Step 1: падающие тесты (транзит Солнца к натальному Солнцу за год даёт соединение; синастрия двух одинаковых карт даёт соединения по всем телам).
- [ ] Step 2: реализация.
- [ ] Step 3: PASS, коммит.

### Task 2: store — products, orders, payments

**Files:** Create `internal/store/migrations/0003_orders.sql`, `internal/store/orders.go`, `internal/store/orders_test.go`

Схема по спеке §9. `products` наполняется миграцией, `orders.product_code` ссылается на неё.

- `CreateOrder(ctx, userID int64, code string, chartID, partnerChartID *int64) (int64, error)` — статус `new`.
- `MarkOrderPaid`, `MarkOrderDelivered`, `MarkOrderFailed(ctx, id, err)`.
- `SavePayment(ctx, Payment) error`, `MarkPaymentRefunded(ctx, chargeID) (int64, error)`.
- `PendingOrders(ctx, limit int) ([]Order, error)` — оплаченные и не доставленные, старые первыми.
- `LatestBirth(ctx, userID) (Birth, error)`, `MarkFreeTransitUsed(ctx, userID) error`.

- [ ] Step 1: падающие тесты (полный путь заказа, повторная выдача бесплатного товара, выборка очереди).
- [ ] Step 2: миграция + репозиторий.
- [ ] Step 3: PASS, коммит.

### Task 3: orders — каталог

**Files:** Create `internal/orders/catalog.go`, `internal/orders/catalog_test.go`

- `type Product struct { Code, Title, Description string; PriceStars int; RequiresPartner, DeliversPDF bool }`
- `var Catalog []Product`, `func ByCode(code string) (Product, bool)`, `func (p Product) IsFree() bool`.
- Тест сверяет каталог с таблицей спеки и с содержимым миграции.

- [ ] Step 1: падающий тест. [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 4: content — разборы

**Files:** Create `internal/content/analysis.go`, `internal/content/analysis_test.go`

- `type Analysis = render.Analysis` — заголовок, вступление и блоки «подзаголовок + текст».
- `func (g *Generator) Analysis(ctx, kind string, facts string) (render.Analysis, error)` — общий промпт: голос канала, запреты (§6.5), честная оговорка при `time_unknown`, строгий JSON.
- `func FormatNatal(n astro.NatalChart, b BirthFacts) string`, `func FormatTransits([]astro.Aspect) string`, `func FormatSynastry(...) string` — факты для промпта.
- `func FallbackAnalysis(kind string, facts string) render.Analysis` — разбор без LLM (только астрономия), чтобы оплаченный заказ не завис.

- [ ] Step 1: падающие тесты (валидация ответа, фолбэк, наличие оговорки без времени рождения).
- [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 5: render — HTML разбора и PDF

**Files:** Create `internal/render/analysis.go`, `internal/render/pdf.go`, тесты; добавить `internal/render/fonts/*.ttf`

- `func RenderAnalysis(a Analysis, e *EmojiRenderer) (string, error)` — HTML, экранирование, лимит 4096 с обрезкой по блокам.
- `func RenderPDF(a Analysis) ([]byte, error)` — fpdf, шрифт DejaVu через `go:embed`, кириллица, заголовок и блоки.

- [ ] Step 1: падающие тесты (в PDF есть сигнатура `%PDF`, кириллица не падает; HTML экранирован).
- [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 6: orders — воркер очереди и доставка

**Files:** Create `internal/orders/worker.go`, `internal/orders/worker_test.go`

- `type Worker struct{...}`, `func NewWorker(...) *Worker`, `func (w *Worker) Run(ctx, every time.Duration)`, `func (w *Worker) ProcessOnce(ctx) error`.
- Один заказ: карта рождения → расчёт (`NatalChart`/`TransitsTo`/`Synastry`) → `content.Analysis` (при отказе LLM — фолбэк) → HTML в ЛС → PDF документом, если товар его отдаёт → `MarkOrderDelivered`.
- Ошибка расчёта: `MarkOrderFailed` + алерт админу, пользователю честное сообщение.

- [ ] Step 1: падающие тесты (доставка текстом, доставка с PDF, ошибка помечает заказ и не теряет его).
- [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 7: bot — меню, инвойс, оплата

**Files:** Create `internal/bot/orders.go`, `internal/bot/orders_test.go`; Modify `internal/bot/handlers.go`, `internal/bot/publisher.go` (Sender + SendDocument)

- `/order` и кнопка из вечернего поста показывают меню товаров (inline-клавиатура).
- Нет карты рождения — сначала FSM `/birthday`, после сохранения возвращаемся к выбранному товару.
- Платный товар: `SendInvoice` с `Currency: "XTR"`, `Payload: order:<id>`; `PreCheckoutQuery` → `AnswerPreCheckoutQuery(ok)`; `successful_payment` → `SavePayment` + `MarkOrderPaid` + сообщение «считаю карту…».
- Бесплатный `transit_week`: заказ создаётся сразу, `free_transit_used` защищает от повтора.
- `Sender` получает `SendDocument`.

- [ ] Step 1: падающие тесты (выбор товара без карты, выставление инвойса, оплата ставит заказ в очередь, повторный бесплатный отклоняется).
- [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 8: wiring

**Files:** Modify `cmd/bot/main.go`, `internal/config/config.go`

- Воркер очереди стартует рядом с планировщиком, интервал из `ORDER_WORKER_INTERVAL` (по умолчанию 30s).
- [ ] Step 1: `go vet ./...` и полный `go test ./...` PASS. [ ] Step 2: коммит.

## Проверка после реализации

```bash
docker compose run --rm dev go vet ./...
docker compose run --rm dev go test ./...
```
