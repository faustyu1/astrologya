# Фаза 3: данные рождения — FSM, геокодинг, таймзоны — план реализации

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Бот умеет собирать данные рождения пользователя: дата, время (опционально, с явным «не знаю»), место рождения (текстом с геокодингом). Данные сохраняются в БД и используются далее для транзитов, синастрии и разборов. Добавляется `/delete_me` для полного удаления (требование обработки персональных данных).

**Architecture:** Нового в `astro` — `NatalChart` с домами Placidus, Асцендентом и MC (требуется уже сейчас как фундамент и для проверки). В `external` — клиент Nominatim. Таймзона по координатам — чистый Go оффлайн через `ringsaturn/tzf` (встроенные данные, без сети). FSM состояний живёт в `internal/bot`, состояния в памяти (персональный бот, потеря состояния между рестартами приемлема; завершённые карты живут в БД). Секреты только из окружения.

**Tech Stack:** Go 1.26, pgx/v5, Nominatim (HTTP), `ringsaturn/tzf` v1.2.5, telego (клавиатуры ReplyKeyboardMarkup).

Спека: [`docs/superpowers/specs/2026-08-07-astrology-bot-design.md`](../specs/2026-08-07-astrology-bot-design.md)

## Global Constraints

- Все прежние правила сохраняются: тесты только в Docker, коммиты по задачам на английском.
- Внешние сервисы (Nominatim) в тестах не вызываются — `httptest.Server`.
- `tzf` в тестах не инициализируется: обёртка передаётся интерфейсом, реальный инстанс — по одному на процесс (тяжёлый, ~вся планета в памяти).

**Данные рождения (спека §8):**

- Дата рождения — обязательно.
- Время рождения — опционально, с явным «не знаю» (кнопка). Если время неизвестно: берём 12:00 местного времени, дома и Асцендент не считаем, флаг `time_unknown` в БД и в промпте честно пишем «без точного времени дома не рассчитаны».
- Место рождения — текстом, с подсказками через Nominatim. Координаты → таймзона через `tzf` локально, без сети.
- `/delete_me` — полное удаление пользователя и всех карт каскадом.
- Схема БД (спека §9): `users`, `birth_charts`.

Структура ответа Nominatim: массивы объектов, у каждого `display_name`, `lat`, `lon`, `type`. Для города выбираем первый результат с разумным `type`-фильтром.

## Файловая структура

| Файл | Ответственность |
|---|---|
| `internal/astro/natal.go` | натальная карта: дома, Ascendant, MC, аспекты |
| `internal/external/nominatim.go` | клиент Nominatim: поиск места по тексту |
| `internal/tz/` (новый пакет) | таймзона по координатам через tzf |
| `internal/store/migrations/0002_birth.sql` | таблицы users, birth_charts |
| `internal/store/users.go` | репозиторий пользователей |
| `internal/store/births.go` | репозиторий карт рождения |
| `internal/bot/fsm.go` | машина состояний сбора данных рождения |
| `internal/bot/handlers.go` | маршрутизация команд |

---

### Task 1: astro — NatalChart (дома Placidus, Asc, MC, аспекты)

**Files:**
- Create: `internal/astro/natal.go`, `internal/astro/natal_test.go`

**Interfaces:**
- Produces:
  - `type House int` (1..12)
  - `type NatalChart struct { Bodies []BodyPos; Houses []float64; Ascendant float64; MC float64; AscSign Sign; TimeUnknown bool }`
  - `func (e *Ephemeris) NatalChart(birth time.Time, loc Location, timeUnknown bool) (Natal, error)`

Реализация:
- Тела — `Positions(birth, AllBodies...)`.
- Дома — `swe.Houses(JulianDay(birth), loc.Lat, loc.Lon, 'P', cusps, ascmc)`. `ascmc[0]` — Асцендент, `ascmc[1]` — MC.
- `AscSign` — знак Асц по его долготе. Позиции тел, Asc и MC нормализуются в `[0,360)`.
- Если `timeUnknown` — дома не считаем, `Houses` пуст, Asc/MC нулевые.
- Golden-тест: J2000.0, Москва (Lat 55.7558, Lon 37.6173, Alt 144): Асц `87.7883°`, MC `315.6134°` (эталон из спеки §2.1 и плана Фазы 1).

- [x] **Step 1: падающий golden-тест** — `TestNatalChartMoscowJ2000` (Asc 87.7883/MC 315.6134, допуск 1'), тела в натальной карте совпадают с позициями из `DailySnapshot`.
- [x] **Step 2: реализация `natal.go`.**
- [x] **Step 3: PASS, коммит.**

---

### Task 2: external — геокодинг Nominatim

**Files:**
- Create: `internal/external/nominatim.go`, `internal/external/nominatim_test.go`

**Interfaces:**
- Produces:
  - `type GeoPlace struct { DisplayName string; Lat, Lon float64; Type string }`
  - `type NominatimClient struct{}`, `func NewNominatimClient(httpClient *http.Client) *NominatimClient`
  - `func (c *NominatimClient) Search(ctx context.Context, query string) ([]GeoPlace, error)`
  - `func (c *NominatimClient) SetBaseURL(u string)` — только для тестов

Запрос: `GET /search?q=Москва&format=json&limit=5&accept-language=ru`. Соблюдаем требования Nominatim: обязательно `User-Agent` (передаётся из конфига — `externalNomAddress`), не злоупотребляем.

- [x] **Step 1: падающий тест** — httptest отдаёт 2 места, клиент парсит; не-200 → ошибка; Result — отсортированные по важности (первый — тот, что с нужным типом).
- [x] **Step 2: реализация.**
- [x] **Step 3: PASS, коммит.**

---

### Task 3: tz — таймзона по координатам (оффлайн)

**Files:**
- Create: `internal/tz/tz.go`, `internal/tz/tz_test.go`

**Interfaces:**
- Produces:
  - `type ZoneFinder interface { For(lat, lon float64) (string, error) }`
  - `type Finder struct{ f *tzf.DefaultFinder }`
  - `func New() (*Finder, error)` — ленивая загрузка: первый вызов грузит данные (~10-100 МБ), повторные переиспользуют.
  - `func (f *Finder) For(lat, lon float64) (string, error)` — возвращает IANA-имя («Europe/Moscow») или `ErrNoTimezone`.
  - `func (f *Finder) Load(tz string) (*time.Location, error)` — подгрузка локали через `time.LoadLocation`.

Тест не грузит настоящие данные: `ZoneFinder` — интерфейс, а сам `Finder` не тестируется без данных (данные тяжёлые). Добавляем реализацию-заглушку для тестов.

- [x] **Step 1: тест на заглушку** — подменяемый finder возвращает «Europe/Moscow», `Load` выдаёт корректный `time.Location`.
- [x] **Step 2: реализация `tz.go`.**
- [x] **Step 3: PASS, коммит.**

---

### Task 4: store — миграции и репозитории

**Files:**
- Create: `internal/store/migrations/0002_birth.sql`, `internal/store/users.go`, `internal/store/births.go`
- Modify: `internal/store/store_test.go` — если нужно

Схема (спека §9):

```sql
CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,
    tg_id BIGINT UNIQUE NOT NULL,
    username TEXT,
    first_name TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    is_banned BOOLEAN NOT NULL DEFAULT false,
    ban_reason TEXT,
    free_transit_used BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE birth_charts (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label TEXT NOT NULL DEFAULT 'основная',
    birth_date DATE NOT NULL,
    birth_time TIME,
    time_unknown BOOLEAN NOT NULL DEFAULT true,
    place_name TEXT NOT NULL,
    lat DOUBLE PRECISION NOT NULL,
    lon DOUBLE PRECISION NOT NULL,
    tz TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

**Interfaces:**
- `func (s *Store) CreateUser(ctx, tgID int64, username, firstName string) (int64, error)` — on conflict (tg_id) возвращает существующего.
- `func (s *Store) GetUserByTGID(ctx, tgID int64) (User, error)`
- `func (s *Store) SaveBirth(ctx, userID int64, b Birth) (int64, error)`
- `type User struct {...}`, `type Birth struct {...}`
- `func (s *Store) DeleteUser(ctx, tgID int64) error` — ON DELETE CASCADE удалит карты.

- [x] **Step 1: падающие тесты** (store_test.go с testStore): create-get пользователя идемпотентно; сохранение карты; удаление каскадом.
- [x] **Step 2: миграция + репозитории.**
- [x] **Step 3: PASS, коммит.**

---

### Task 5: bot — FSM сбора данных рождения

**Files:**
- Create: `internal/bot/fsm.go`, `internal/bot/fsm_test.go`
- Modify: `internal/bot/handlers.go`

**Interfaces:**
- `type BirthData struct { Date time.Time; TimeUnknown bool; Time *time.Time; Place string; Lat, Lon float64; TZ string }`
- `type FSM struct { mu sync.Mutex; states map[int64]fsmState }`
- `func NewFSM(geo Geocoder, zones ZoneFinder) *FSM`
- Состояния: `waiting_date → waiting_time → waiting_place → done` (с подтверждением).

Диалог:
1. `/birthday` (или ответ) — просит дату (ДД.ММ.ГГГГ).
2. Спрашивает время: кнопки «12:00» / «Не знаю время» + ввод СЧЧ:ММ.
3. Просит место текстом («Москва, Россия»).
4. Геокодит (Nominatim), берёт таймзону (tzf).
5. Показывает сводку («Родился: 15.05.1990, 12:30, Москва, Europe/Moscow») и кнопки Подтвердить / Отменить.
6. Подтверждение → `SaveBirth`, FSM завершён.
7. `/delete_me` — удаляет пользователя и все карты каскадом.

Машина в памяти: если пользователь вышел из диалога (новое сообщение не по шагам) — номер шага сохраняет; «отмена» (сообщение «Отмена» или `/cancel`) сбрасывает состояние.

- [x] **Step 1: падающие тесты FSM** — переходы состояний по сообщениям, неумирание на мусоре, «не знаю время», отмена.
- [x] **Step 2: реализация `fsm.go` + интеграция в handlers (`/birthday`, `/delete_me`).**
- [x] **Step 3: PASS, коммит.**

---

### Task 6: интеграция в конфиг и main

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `cmd/bot/main.go`

**Interfaces:**
- Config: `func (c Config) Nominatim()` — User-Agent по умолчанию, домен `https://nominatim.openstreetmap.org` (из env, для тестов).

- [x] **Step 1: тест конфига** — дефолт HTTP-клиента (таймаут 10s), User-Agent упоминается в фетчере.
- [x] **Step 2: main** — создать `tz.New()`, `external.NewNominatimClient`, `bot.NewFSM`, передать в `bot.NewHandler`. Один экземпляр tzf на процесс.
- [x] **Step 3: `go vet ./...`, полный `go test ./...` PASS.**
- [x] **Step 4: коммит.**

---

## Проверка после реализации

```bash
docker compose run --rm dev go vet ./...
docker compose run --rm dev go test ./... -v
```

Ожидается: PASS всех пакетов, `go vet` без замечаний. Боевой прогон FSM — живым ботом ручным тестом через Telegram.