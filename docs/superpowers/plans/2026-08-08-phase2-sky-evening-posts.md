# Фаза 2: посты sky и evening, внешние источники — план реализации

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Бот публикует три поста в день: `daily` (08:00, уже есть), `sky` (14:00 — астрономическое событие дня, картинка NASA APOD, Kp-индекс NOAA) и `evening` (20:00 — карта Таро дня, лунный день, настрой на завтра, CTA на разбор).

**Architecture:** Событие дня выбирается из уже посчитанного снапшота детерминированно — это астрономия, не выдумка LLM. APOD и Kp тянутся из внешних API отдельными клиентами; их недоступность не отменяет пост (печатается без картинки и без Kp). Карта Таро выбирается из колоды 78 карт по `fnv(date)` — детерминированно, без модели. LLM пишет только тексты поверх фактов.

**Tech Stack:** Go 1.26, telego, OpenRouter (уже есть), NASA APOD API, NOAA SWPC JSON product.

Спека: [`docs/superpowers/specs/2026-08-07-astrology-bot-design.md`](../specs/2026-08-07-astrology-bot-design.md)

## Global Constraints

- Все прежние правила Фазы 1 сохраняются: тесты только в Docker (`docker compose run --rm dev go test ./...`), коммиты по задачам.
- Внешние сервисы (NASA, NOAA) в тестах не вызываются — используются `httptest.Server` и подменяемые интерфейсы.
- Недоступность APOD/NOAA — штатная ситуация, а не ошибка публикации: пост уходит без картинки и/или без Kp. Алерт админу не нужен (порог шума).
- Событие дня (`EventOfDay`) детерминированно и не зависит от LLM: его можно пересчитать для любого снапшота.
- Карта Таро: колода 78 карт, seed = `fnv(date)`. Одинаковая дата → одинаковая карта.
- Промпт, как и в `daily`, получает только реальные числа из снапшота + Kp и название APOD-картинки как факты.
- Лимит подписи к фото — 1024 символа (спецификация Telegram). Текст `sky` должен в него влезать; проверяется в рендере.
- Лимит сообщения — 4096 символов, проверяется для `evening`.
- `evening` содержит CTA на разбор: пока это текст-ссылка на бота, оплата появится позже.

## Файловая структура

| Файл | Ответственность |
|---|---|
| `internal/external/apod.go` | клиент NASA APOD |
| `internal/external/kp.go` | клиент NOAA SWPC Kp-index |
| `internal/astro/event.go` | выбор события дня из снапшота |
| `internal/content/tarot.go` | колода 78 карт, `CardOfDay` |
| `internal/content/sky.go` | промпт и пайплайн поста `sky` |
| `internal/content/evening.go` | промпт и пайплайн поста `evening` |
| `internal/render/sky.go` | HTML поста `sky`, проверка лимита подписи |
| `internal/render/evening.go` | HTML поста `evening` |
| `internal/bot/publisher.go` | `PublishSky`, `PublishEvening`, `SendPhoto` |

---

### Task 1: external — APOD и Kp

**Files:**
- Create: `internal/external/apod.go`, `internal/external/apod_test.go`, `internal/external/kp.go`, `internal/external/kp_test.go`

**Interfaces:**
- Produces:
  - `type APOD struct { Date string; Title, Explanation, URL, MediaType string }`
  - `type APODClient struct{}`, `func NewAPODClient(apiKey string, httpClient *http.Client) *APODClient`
  - `func (*APODClient) ForDate(ctx context.Context, date time.Time) (*APOD, error)`
  - `type KpReading struct { Time time.Time; Value float64 }`
  - `type KPClient struct{}`, `func NewKPClient(httpClient *http.Client) *KPClient`
  - `func (*KPClient) Latest(ctx context.Context) (KpReading, error)`

#### APOD

API: `https://api.nasa.gov/planetary/apod?api_key=KEY&date=YYYY-MM-DD`. Ответ — JSON с `url`, `title`, `explanation`, `media_type`. `media_type` бывает `image` и `video`; постим только картинку, поэтому `Video` помечается отдельно — рендерер решает.

- [ ] **Step 1: падающий тест** — `httptest.Server` отдаёт валидный JSON, клиент разбирает поля; второй кейс — не-200 и мусор в теле.
- [ ] **Step 2: реализация** — GET с `api_key` и `date`, разбор JSON, таймаут по умолчанию 30s.
- [ ] **Step 3: `go test ./internal/external/` PASS, коммит.**

#### Kp

API: `https://services.swpc.noaa.gov/products/noaa-planetary-k-index.json`. Ответ — JSON-массив строк: первая строка — заголовки, последующие — `["time_tag", "estimated_kp", ...]`. Берём последнюю строку.

- [ ] **Step 4: падающий тест** — заголовок + две строки данных, клиент возвращает значение последней.
- [ ] **Step 5: реализация** — разбор массива массивов, последний элемент, `value` как `float64`.
- [ ] **Step 6: PASS, коммит.**

---

### Task 2: astro — EventOfDay

**Files:**
- Create: `internal/astro/event.go`, `internal/astro/event_test.go`

**Interfaces:**
- Produces:
  - `type SkyEvent struct { Title string; Kind string; At *time.Time; Description string }`
  - `func EventOfDay(s Snapshot) SkyEvent`

Правила выбора (по приоритету, детерминированно):
1. Полнолуние/новолуние — точные соединение/оппозиция Солнце–Луна в сутках (по `Aspects` с `Exact`).
2. Луна без курса, если период заметный (≥ 2 часов). Период VoC всегда заканчивается ингрессом, поэтому без этого приоритета ингресс съедал бы день, главная особенность которого — отсутствие курса.
3. Ингресс Луны в знак в эти сутки (`Moon.IngressAt` внутри дня).
4. Точный аспект с участием быстрого тела (по `Aspects` с `Exact`), самый тесный орб.
5. Фолбэк: «Луна в знаке X, N лунный день».

`Title` — короткий заголовок («Полнолуние», «Луна переходит в Стрельца»), `Description` — факты для промпта.

- [ ] **Step 1: падающий тест** — набор снапшотов, для каждого ожидаемый тип события.
- [ ] **Step 2: реализация.**
- [ ] **Step 3: PASS, коммит.**

---

### Task 3: content — колода Таро

**Files:**
- Create: `internal/content/tarot.go`, `internal/content/tarot_test.go`

**Interfaces:**
- Produces:
  - `type TarotCard struct { Name, Meaning string; Major bool; Number int }`
  - `var TarotDeck = [78]TarotCard`
  - `func CardOfDay(date time.Time) TarotCard`

Колода: 22 старших аркана (0–XXI) + 56 младших (4 масти × 14: Туз, 2–10, Паж, Рыцарь, Королева, Король). У каждой карты — имя и короткое значение в 1 предложение (для фолбэка и подписи).

Seed: `fnv32(date.Format("2006-01-02"))` → `index % 78`.

- [ ] **Step 1: падающий тест** — карта одинакова для одной даты, разная для разных, индекс в границах колоды.
- [ ] **Step 2: реализация колоды.**
- [ ] **Step 3: PASS, коммит.**

---

### Task 4: content — sky

**Files:**
- Create: `internal/content/sky.go`, `internal/content/sky_test.go`

**Interfaces:**
- Consumes: `EventOfDay`, `external.APOD`, `external.KpReading`
- Produces:
  - `type SkyContent struct { Event astro.SkyEvent; Kp *float64; KpComment string; Photo *PhotoRef }`
  - `type PhotoRef struct { URL, Credit string }`
  - `func (g *Generator) Sky(ctx context.Context, s astro.Snapshot, apod *external.APOD, kp *external.KpReading) (render.SkyContent, error)`
  - `func FallbackSky(s astro.Snapshot, kp *external.KpReading) render.SkyContent`

Промпт: системный промпт про тон + факты `FormatSnapshot` + событие дня + Kp (если есть) + название APOD (если есть). Модель возвращает JSON `{"text": "..."}` — 2–4 предложения про событие дня. Валидация: не пусто, ≤ 600 символов.

Фолбэк: событие дня + шаблонный текст, Kp — «спокойно/умеренно/активно» по значению.

APOD в тексте не обязателен: картинка — это вложение, а не содержание.

- [ ] **Step 1: падающий тест** — stub-клиент, payload в промпте содержит событие; пустой текст отклоняется.
- [ ] **Step 2: реализация.**
- [ ] **Step 3: PASS, коммит.**

---

### Task 5: content — evening

**Files:**
- Create: `internal/content/evening.go`, `internal/content/evening_test.go`

**Interfaces:**
- Produces:
  - `type EveningContent struct { Card TarotCard; Mood string }`
  - `func (g *Generator) Evening(ctx context.Context, s astro.Snapshot) (render.EveningContent, error)`
  - `func FallbackEvening(s astro.Snapshot) render.EveningContent`

Промпт: факты дня + карта дня. Модель возвращает JSON `{"mood": "..."}` — «настрой на завтра», 2–3 предложения, ≤ 500 символов.

Фолбэк: значение карты + стандартная фраза про завтра.

- [ ] **Step 1: падающий тест.**
- [ ] **Step 2: реализация.**
- [ ] **Step 3: PASS, коммит.**

---

### Task 6: render — RenderSky

**Files:**
- Create: `internal/render/sky.go`, `internal/render/sky_test.go`

**Interfaces:**
- Produces:
  - `type SkyPost struct { Caption string; Photo *PhotoRef }`
  - `func RenderSky(s astro.Snapshot, c content.SkyContent, e *EmojiRenderer) (SkyPost, error)`
  - `const PhotoCaptionLimit = 1024`

Структура подписи:

```
🌌 <b>8 августа · событие дня</b>

<event.Title> — <text от модели>

🧲 Kp: 3 (спокойно)   — только если Kp есть

📷 APOD: <title> · NASA   — только если Photo есть
```

Всё экранируется `html.EscapeString`. Длина подписи ≤ 1024 runes, иначе `ErrTooLong`. `Caption` всегда текстовый; если `Photo != nil` — публикация идёт как фото+подпись.

- [ ] **Step 1: падающий тест** — событие в заголовке, Kp и APOD присутствуют/отсутствуют по входу, лимит 1024.
- [ ] **Step 2: реализация.**
- [ ] **Step 3: PASS, коммит.**

---

### Task 7: render — RenderEvening

**Files:**
- Create: `internal/render/evening.go`, `internal/render/evening_test.go`

**Interfaces:**
- Produces:
  - `func RenderEvening(s astro.Snapshot, c content.EveningContent, e *EmojiRenderer) (string, error)`

Структура:

```
🃏 <b>8 августа · Карта дня</b>

<b>XVI Башня</b>
<значение карты>

🌙 14 лунный день · Луна в Стрельце

<b>Настрой на завтра</b>
<mood>

🔮 Персональный разбор — @bot_username
```

Длина ≤ 4096 runes.

- [ ] **Step 1: падающий тест.**
- [ ] **Step 2: реализация.**
- [ ] **Step 3: PASS, коммит.**

---

### Task 8: bot — Sender.SendPhoto и публикация sky/evening

**Files:**
- Modify: `internal/bot/publisher.go`, `internal/bot/publisher_test.go`

**Interfaces:**
- Modify: `type Sender` — добавить `SendPhoto(ctx, chatID, caption string, photoURL string) (int, error)`
- Produces:
  - `func (p *Publisher) PublishSky(ctx context.Context, date time.Time) error`
  - `func (p *Publisher) PublishEvening(ctx context.Context, date time.Time) error`

`PublishSky`: ключ `sky:YYYY-MM-DD`. Снапшот → `EventOfDay` → APOD (если ключ задан) → Kp → `Generator.Sky` → `RenderSky` → если фото — `SendPhoto`, иначе `SendHTML`. Фолбэк без LLM так же, как в daily. Ошибки APOD/Kp не валят пост — логируются.

`PublishEvening`: ключ `evening:YYYY-MM-DD`. Снапшот → `Generator.Evening` → `RenderEvening` → `SendHTML`.

- [ ] **Step 1: падающий тест** — фейковый sender с `SendPhoto`, фейковые APOD/Kp; идемпотентность; фолбэк при мёртвом LLM; пост без APOD идёт текстом.
- [ ] **Step 2: реализация.**
- [ ] **Step 3: PASS, коммит.**

---

### Task 9: конфиг, main, расписание

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `cmd/bot/main.go`, `.env.example`

**Interfaces:**
- Produces (config):
  - `PostTimeSky string` (default `14:00`)
  - `PostTimeEvening string` (default `20:00`)
  - `NASAAPIKey string` (может быть пустым — тогда пост без картинки)

- [ ] **Step 1: тест конфига** — дефолты и разбор.
- [ ] **Step 2: main** — создать `external`-клиентов, прокинуть в Publisher, добавить два `sch.AddDaily`. `PUBLISH_NOW=sky|evening` вручную.
- [ ] **Step 3: `.env.example`** — `POST_TIME_SKY`, `POST_TIME_EVENING`, `NASA_API_KEY`.
- [ ] **Step 4: `go vet ./...`, полный `go test ./...` PASS.**
- [ ] **Step 5: коммит.**

---

## Проверка после реализации

```bash
docker compose run --rm dev go vet ./...
docker compose run --rm dev go test ./... -v
```

Ожидается: PASS всех пакетов, `go vet` без замечаний.
