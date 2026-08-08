# Фаза 1: ежедневный пост в канал — план реализации

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Бот ежедневно в 08:00 MSK публикует в `@astrologyanescam` пост с реально вычисленным положением планет и сгенерированными LLM текстами для 12 знаков.

**Architecture:** Астрономия считается локально через Swiss Ephemeris и складывается в структуру-снапшот. Снапшот сериализуется в промпт как факты, LLM одним вызовом возвращает JSON с 12 текстами. Рендерер собирает HTML, планировщик с идемпотентными джобами публикует. Слои не знают друг о друге: `astro` не знает про LLM, `llm` не знает про астрологию, `render` не знает про БД.

**Tech Stack:** Go 1.26, telego, Swiss Ephemeris (swephgo + cgo), PostgreSQL 16 (pgx/v5, goose), robfig/cron, OpenRouter HTTP.

Спека: [`docs/superpowers/specs/2026-08-07-astrology-bot-design.md`](../specs/2026-08-07-astrology-bot-design.md)

## Global Constraints

- Go 1.26+, модуль `github.com/faustyu/astrologya`.
- Проверенные версии зависимостей: `mshafiee/swephgo` v1.1.0, `mymmrac/telego` v1.11.1. В telego v1.11.1 методы принимают контекст первым аргументом: `bot.SendMessage(ctx, params)`. При другой версии сигнатуры сверить по `go doc`.
- `CGO_ENABLED=1` обязателен. Сборка и тесты выполняются **только внутри Docker**: `docker compose run --rm dev go test ./...`. На хосте `go test` не запускается — libswe там нет.
- `libswe.a` использует математику из libm, которая в Debian отдельная библиотека. Без `-lm` в `CGO_LDFLAGS` линковка падает на `undefined reference to 'sin'`. На macOS этого не видно — там libm часть системной библиотеки.
- **Путь к эфемеридам слетает в глобальном состоянии библиотеки.** В ходе длинных серий расчётов по разным телам `swed.ephepath` сбрасывается на зашитый по умолчанию, и Хирон перестаёт считаться с ошибкой «file not found», хотя файл на месте. Планеты дефект скрывают: для них библиотека молча откатывается на аналитическую теорию Мошье. Лечение — обёртка `Ephemeris.calc` повторяет расчёт один раз, восстановив путь. Вызывать `SetEphePath` перед каждым расчётом нельзя: внутри она делает `swi_close_keep_topo_etc()` и закрывает все файлы.
- Строки в `swephgo` уходят в C как есть, поэтому путь передаётся с завершающим нулём: `[]byte(path + "\x00")`.
- Эфемериды: флаги `swe.SeflgSwieph | swe.SeflgSpeed`, путь к файлам из `SWE_EPHE_PATH`. Файлы `sepl_18.se1`, `semo_18.se1`, `seas_18.se1`.
- Вызовы `swephgo` сериализуются мьютексом внутри библиотеки — весь расчёт идёт в одной горутине, параллельных вызовов `Ephemeris` не делать.
- Зодиак тропический, дома Placidus (`int('P')`), опорная точка канала — Москва: широта `55.7558`, долгота `37.6173`, высота `144`, таймзона `Europe/Moscow`.
- Орбисы: соединение 8°, оппозиция 8°, трин 7°, квадрат 7°, секстиль 5°.
- Все долготы нормализуются в `[0, 360)`. Допуск в golden-тестах — 1 угловая минута (`1.0/60.0` градуса).
- Секреты только из переменных окружения. `.env` в `.gitignore`, коммитить нельзя.
- Лимит длины сообщения Telegram — 4096 символов, проверяется до отправки.
- Каждая задача заканчивается коммитом. Сообщения коммитов на английском, тело — по необходимости.

## Проверенные эталонные значения

Получены прогоном `swephgo` v1.1.0 против `libswe.a`. Использовать в golden-тестах как есть.

JD 2451545.0 (2000-01-01 12:00 UT):

| Величина | Значение |
|---|---|
| `Julday(2000,1,1,12.0,SeGregCal)` | `2451545.0` |
| Солнце, долгота | `280.36892°` |
| Луна, долгота | `223.32375°` |
| Меркурий, долгота | `271.88928°` |
| Плутон, долгота | `251.45478°` |
| Хирон, долгота | `251.61763°` |
| Средний узел, долгота / скорость | `125.04065°` / `−0.05295` (ретро) |
| Лилит (`SeMeanApog`), долгота | `263.46433°` |
| Placidus Москва: Asc / MC | `87.7883°` / `315.6134°` |

Москва, 2026-08-08: восход `04:49:49` MSK, закат `20:19:16` MSK.

---

## Файловая структура

| Файл | Ответственность |
|---|---|
| `cmd/bot/main.go` | wiring, graceful shutdown |
| `internal/config/config.go` | чтение и валидация окружения |
| `internal/astro/body.go` | типы `Body`, `Sign`, нормализация углов |
| `internal/astro/ephemeris.go` | обёртка Swiss Ephemeris: позиции тел |
| `internal/astro/aspect.go` | аспекты, орбисы, время точного аспекта |
| `internal/astro/moon.go` | фаза, лунный день, Луна без курса |
| `internal/astro/sun.go` | восход и закат |
| `internal/astro/snapshot.go` | сборка `Snapshot` за сутки |
| `internal/store/migrations/` | goose SQL |
| `internal/store/store.go` | пул pgx, применение миграций |
| `internal/store/snapshots.go` | репозиторий снапшотов |
| `internal/store/generations.go` | репозиторий генераций и кэш |
| `internal/store/posts.go` | репозиторий постов |
| `internal/store/jobs.go` | репозиторий джоб |
| `internal/llm/client.go` | HTTP-клиент OpenRouter, цепочка моделей |
| `internal/llm/limiter.go` | лимиты 20/мин и 1000/сутки, приоритеты |
| `internal/llm/json.go` | извлечение JSON из ответа модели |
| `internal/render/emoji.go` | реестр premium emoji с фолбэком |
| `internal/render/daily.go` | HTML главного поста |
| `internal/content/daily.go` | промпт и пайплайн ежедневного поста |
| `internal/scheduler/scheduler.go` | cron и обработчик очереди джоб |
| `internal/bot/publisher.go` | публикация в канал, алерты админу |

---

### Task 1: Каркас — Docker, libswe, Postgres, конфиг

Задача даёт окружение, в котором вообще возможно собрать проект. Без неё ни один тест не запустится.

**Files:**
- Create: `go.mod`, `Dockerfile`, `docker-compose.yml`, `.env.example`, `internal/config/config.go`, `internal/config/config_test.go`, `cmd/bot/main.go`

**Interfaces:**
- Consumes: ничего
- Produces: `config.Config` со всеми полями окружения; `config.Load() (Config, error)`

- [ ] **Step 1: Создать модуль и подтянуть swephgo**

```bash
go mod init github.com/faustyu/astrologya
GOFLAGS=-mod=mod go get github.com/mshafiee/swephgo@v1.1.0
```

- [ ] **Step 2: Написать Dockerfile**

`git clone --depth 1` тянет и каталог `ephe` целиком (~379 МБ), но слой кэшируется и пересобирается только при смене базового образа.

```dockerfile
FROM golang:1.26-bookworm AS swe
RUN apt-get update && apt-get install -y --no-install-recommends git make ca-certificates \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /swe
RUN git clone --depth 1 https://github.com/aloistr/swisseph.git . \
 && make libswe.a \
 && mkdir -p /ephe \
 && cp ephe/sepl_18.se1 ephe/semo_18.se1 ephe/seas_18.se1 /ephe/

FROM swe AS dev
WORKDIR /app
ENV CGO_ENABLED=1 \
    CGO_CFLAGS=-I/swe \
    CGO_LDFLAGS="-L/swe -lm" \
    SWE_EPHE_PATH=/ephe \
    TZ=Europe/Moscow
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM dev AS builder
RUN go build -trimpath -o /out/bot ./cmd/bot

FROM debian:bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/*
COPY --from=builder /out/bot /app/bot
COPY --from=swe /ephe /app/ephe
ENV SWE_EPHE_PATH=/app/ephe TZ=Europe/Moscow
ENTRYPOINT ["/app/bot"]
```

- [ ] **Step 3: Написать docker-compose.yml**

```yaml
services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: astro
      POSTGRES_PASSWORD: astro
      POSTGRES_DB: astro
    ports: ["5433:5432"]
    volumes: ["pgdata:/var/lib/postgresql/data"]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U astro"]
      interval: 5s
      retries: 10

  dev:
    build: {context: ., target: dev}
    env_file: [.env]
    environment:
      DATABASE_URL: postgres://astro:astro@postgres:5432/astro?sslmode=disable
    volumes: [".:/app"]
    depends_on:
      postgres: {condition: service_healthy}
    command: ["sleep", "infinity"]

  bot:
    build: {context: ., target: runtime}
    env_file: [.env]
    environment:
      DATABASE_URL: postgres://astro:astro@postgres:5432/astro?sslmode=disable
    depends_on:
      postgres: {condition: service_healthy}
    restart: unless-stopped

volumes:
  pgdata:
```

- [ ] **Step 4: Написать .env.example**

```
TELEGRAM_BOT_TOKEN=
TELEGRAM_CHANNEL=@astrologyanescam
ADMIN_TELEGRAM_ID=1415937101
OPENROUTER_API_KEY=
OPENROUTER_MODELS=
OPENROUTER_DAILY_LIMIT=1000
PREMIUM_EMOJI=on
SWE_EPHE_PATH=/ephe
TZ=Europe/Moscow
POST_TIME_DAILY=08:00
```

- [ ] **Step 5: Написать падающий тест конфига**

`internal/config/config_test.go`:

```go
package config

import "testing"

func TestLoadRequiresToken(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_CHANNEL", "@astrologyanescam")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("DATABASE_URL", "postgres://x")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when TELEGRAM_BOT_TOKEN is empty")
	}
}

func TestLoadParsesModelsAndDefaults(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@astrologyanescam")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("OPENROUTER_MODELS", "a/b:free, c/d:free")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("ADMIN_TELEGRAM_ID", "1415937101")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.OpenRouterModels) != 2 || c.OpenRouterModels[1] != "c/d:free" {
		t.Fatalf("models = %#v, want two trimmed entries", c.OpenRouterModels)
	}
	if c.OpenRouterDailyLimit != 1000 {
		t.Fatalf("daily limit = %d, want default 1000", c.OpenRouterDailyLimit)
	}
	if c.AdminTelegramID != 1415937101 {
		t.Fatalf("admin id = %d", c.AdminTelegramID)
	}
}
```

- [ ] **Step 6: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/config/ -v
```

Ожидается: FAIL, `undefined: Load`.

- [ ] **Step 7: Реализовать конфиг**

`internal/config/config.go`:

```go
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	TelegramBotToken     string
	TelegramChannel      string
	AdminTelegramID      int64
	DatabaseURL          string
	OpenRouterAPIKey     string
	OpenRouterModels     []string
	OpenRouterDailyLimit int
	PremiumEmoji         bool
	SwePhePath           string
	PostTimeDaily        string
}

func Load() (Config, error) {
	c := Config{
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChannel:  os.Getenv("TELEGRAM_CHANNEL"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		OpenRouterAPIKey: os.Getenv("OPENROUTER_API_KEY"),
		PremiumEmoji:     envOr("PREMIUM_EMOJI", "on") == "on",
		SwePhePath:       envOr("SWE_EPHE_PATH", "/ephe"),
		PostTimeDaily:    envOr("POST_TIME_DAILY", "08:00"),
	}

	for _, m := range strings.Split(os.Getenv("OPENROUTER_MODELS"), ",") {
		if m = strings.TrimSpace(m); m != "" {
			c.OpenRouterModels = append(c.OpenRouterModels, m)
		}
	}

	limit, err := strconv.Atoi(envOr("OPENROUTER_DAILY_LIMIT", "1000"))
	if err != nil {
		return Config{}, fmt.Errorf("config: OPENROUTER_DAILY_LIMIT: %w", err)
	}
	c.OpenRouterDailyLimit = limit

	if v := os.Getenv("ADMIN_TELEGRAM_ID"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("config: ADMIN_TELEGRAM_ID: %w", err)
		}
		c.AdminTelegramID = id
	}

	for _, req := range []struct{ name, val string }{
		{"TELEGRAM_BOT_TOKEN", c.TelegramBotToken},
		{"TELEGRAM_CHANNEL", c.TelegramChannel},
		{"DATABASE_URL", c.DatabaseURL},
		{"OPENROUTER_API_KEY", c.OpenRouterAPIKey},
	} {
		if req.val == "" {
			return Config{}, fmt.Errorf("config: %s is required", req.name)
		}
	}
	if len(c.OpenRouterModels) == 0 {
		return Config{}, fmt.Errorf("config: OPENROUTER_MODELS is required")
	}
	return c, nil
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
```

- [ ] **Step 8: Написать заглушку main**

`cmd/bot/main.go`:

```go
package main

import (
	"log/slog"
	"os"

	"github.com/faustyu/astrologya/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	slog.Info("started", "channel", cfg.TelegramChannel, "models", len(cfg.OpenRouterModels))
}
```

- [ ] **Step 9: Проверить, что тесты проходят и образ собирается**

```bash
cp .env.example .env
docker compose run --rm dev go test ./internal/config/ -v
docker compose build bot
```

Ожидается: PASS обоих тестов, успешная сборка `runtime`-образа.

- [ ] **Step 10: Коммит**

```bash
git add go.mod go.sum Dockerfile docker-compose.yml .env.example cmd internal
git commit -m "feat: project skeleton with Docker, libswe and config"
```

---

### Task 2: astro — типы и позиции небесных тел

**Files:**
- Create: `internal/astro/body.go`, `internal/astro/ephemeris.go`, `internal/astro/ephemeris_test.go`

**Interfaces:**
- Consumes: `config.Config.SwePhePath`
- Produces:
  - `type Body int`, константы `Sun … NorthNode`, `var AllBodies []Body`, `func (Body) String() string`
  - `type Sign int`, константы `Aries … Pisces`, `func (Sign) String() string`
  - `func Norm360(x float64) float64`
  - `func SignOf(lon float64) Sign`, `func DegreeInSign(lon float64) float64`
  - `type BodyPos struct { Body Body; Longitude, Degree, Speed float64; Sign Sign; Retrograde bool }`
  - `type Ephemeris struct{}`, `func NewEphemeris(ephePath string) *Ephemeris`, `func (*Ephemeris) Close()`
  - `func (*Ephemeris) Position(t time.Time, b Body) (BodyPos, error)`
  - `func (*Ephemeris) Positions(t time.Time, bodies ...Body) ([]BodyPos, error)`
  - `func JulianDay(t time.Time) float64`

- [ ] **Step 1: Написать падающий golden-тест**

`internal/astro/ephemeris_test.go`:

```go
package astro

import (
	"math"
	"os"
	"testing"
	"time"
)

const arcmin = 1.0 / 60.0

func testEphemeris(t *testing.T) *Ephemeris {
	t.Helper()
	path := os.Getenv("SWE_EPHE_PATH")
	if path == "" {
		t.Skip("SWE_EPHE_PATH not set; run tests inside Docker")
	}
	e := NewEphemeris(path)
	t.Cleanup(e.Close)
	return e
}

// j2000 — 2000-01-01 12:00 UT, JD 2451545.0.
var j2000 = time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC)

func TestJulianDayAtJ2000(t *testing.T) {
	if got := JulianDay(j2000); math.Abs(got-2451545.0) > 1e-6 {
		t.Fatalf("JulianDay = %.6f, want 2451545.0", got)
	}
}

func TestPositionsMatchReferenceEphemeris(t *testing.T) {
	e := testEphemeris(t)

	for _, tc := range []struct {
		body Body
		lon  float64
	}{
		{Sun, 280.36892},
		{Moon, 223.32375},
		{Mercury, 271.88928},
		{Pluto, 251.45478},
		{Chiron, 251.61763},
		{NorthNode, 125.04065},
		{Lilith, 263.46433},
	} {
		pos, err := e.Position(j2000, tc.body)
		if err != nil {
			t.Fatalf("Position(%s): %v", tc.body, err)
		}
		if math.Abs(pos.Longitude-tc.lon) > arcmin {
			t.Errorf("%s longitude = %.5f, want %.5f", tc.body, pos.Longitude, tc.lon)
		}
	}
}

func TestNorthNodeIsRetrograde(t *testing.T) {
	e := testEphemeris(t)
	pos, err := e.Position(j2000, NorthNode)
	if err != nil {
		t.Fatalf("Position: %v", err)
	}
	if !pos.Retrograde || pos.Speed >= 0 {
		t.Fatalf("node speed = %+.5f, retrograde = %v; want negative speed and retrograde",
			pos.Speed, pos.Retrograde)
	}
}

func TestSignOfAndDegreeInSign(t *testing.T) {
	for _, tc := range []struct {
		lon  float64
		sign Sign
		deg  float64
	}{
		{0, Aries, 0},
		{29.99, Aries, 29.99},
		{30, Taurus, 0},
		{223.32375, Scorpio, 13.32375},
		{359.5, Pisces, 29.5},
		{-1, Pisces, 29},
	} {
		if got := SignOf(tc.lon); got != tc.sign {
			t.Errorf("SignOf(%.5f) = %s, want %s", tc.lon, got, tc.sign)
		}
		if got := DegreeInSign(tc.lon); math.Abs(got-tc.deg) > 1e-9 {
			t.Errorf("DegreeInSign(%.5f) = %.5f, want %.5f", tc.lon, got, tc.deg)
		}
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/astro/ -v
```

Ожидается: FAIL со `undefined: NewEphemeris`.

- [ ] **Step 3: Реализовать типы**

`internal/astro/body.go`:

```go
package astro

import "math"

type Body int

const (
	Sun Body = iota
	Moon
	Mercury
	Venus
	Mars
	Jupiter
	Saturn
	Uranus
	Neptune
	Pluto
	Chiron
	Lilith
	NorthNode
)

// AllBodies — порядок важен: он определяет порядок перечисления в промпте.
var AllBodies = []Body{
	Sun, Moon, Mercury, Venus, Mars, Jupiter, Saturn,
	Uranus, Neptune, Pluto, Chiron, Lilith, NorthNode,
}

var bodyNames = [...]string{
	"Солнце", "Луна", "Меркурий", "Венера", "Марс", "Юпитер", "Сатурн",
	"Уран", "Нептун", "Плутон", "Хирон", "Лилит", "Северный узел",
}

func (b Body) String() string {
	if int(b) < 0 || int(b) >= len(bodyNames) {
		return "неизвестное тело"
	}
	return bodyNames[b]
}

type Sign int

const (
	Aries Sign = iota
	Taurus
	Gemini
	Cancer
	Leo
	Virgo
	Libra
	Scorpio
	Sagittarius
	Capricorn
	Aquarius
	Pisces
)

var signNames = [...]string{
	"Овен", "Телец", "Близнецы", "Рак", "Лев", "Дева",
	"Весы", "Скорпион", "Стрелец", "Козерог", "Водолей", "Рыбы",
}

func (s Sign) String() string {
	if int(s) < 0 || int(s) >= len(signNames) {
		return "неизвестный знак"
	}
	return signNames[s]
}

// Norm360 приводит угол в диапазон [0, 360).
func Norm360(x float64) float64 {
	r := math.Mod(x, 360)
	if r < 0 {
		r += 360
	}
	return r
}

func SignOf(lon float64) Sign {
	return Sign(int(Norm360(lon)/30) % 12)
}

func DegreeInSign(lon float64) float64 {
	return math.Mod(Norm360(lon), 30)
}
```

- [ ] **Step 4: Реализовать обёртку эфемерид**

`internal/astro/ephemeris.go`:

```go
package astro

import (
	"bytes"
	"fmt"
	"sync"
	"time"

	swe "github.com/mshafiee/swephgo"
)

const calcFlags = swe.SeflgSwieph | swe.SeflgSpeed

var sweBody = map[Body]int{
	Sun: swe.SeSun, Moon: swe.SeMoon, Mercury: swe.SeMercury, Venus: swe.SeVenus,
	Mars: swe.SeMars, Jupiter: swe.SeJupiter, Saturn: swe.SeSaturn, Uranus: swe.SeUranus,
	Neptune: swe.SeNeptune, Pluto: swe.SePluto, Chiron: swe.SeChiron,
	Lilith: swe.SeMeanApog, NorthNode: swe.SeMeanNode,
}

type BodyPos struct {
	Body       Body    `json:"body"`
	Longitude  float64 `json:"longitude"`
	Sign       Sign    `json:"-"`
	Degree     float64 `json:"degree"`
	Speed      float64 `json:"speed"`
	Retrograde bool    `json:"retrograde"`
}

// Ephemeris — обёртка Swiss Ephemeris. Библиотека держит глобальное
// состояние и сериализует вызовы внутренним мьютексом, поэтому экземпляр
// должен быть один на процесс, а расчёты идти из одной горутины.
type Ephemeris struct {
	mu sync.Mutex
}

func NewEphemeris(ephePath string) *Ephemeris {
	swe.SetEphePath([]byte(ephePath))
	return &Ephemeris{}
}

func (e *Ephemeris) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	swe.Close()
}

// JulianDay переводит момент времени в юлианский день по UT.
func JulianDay(t time.Time) float64 {
	u := t.UTC()
	hour := float64(u.Hour()) +
		float64(u.Minute())/60 +
		float64(u.Second())/3600 +
		float64(u.Nanosecond())/3.6e12
	return swe.Julday(u.Year(), int(u.Month()), u.Day(), hour, swe.SeGregCal)
}

// JulianDayToTime — обратное преобразование, нужно для времени точных
// аспектов, восходов и закатов.
func JulianDayToTime(jd float64) time.Time {
	return time.Unix(int64((jd-2440587.5)*86400), 0).UTC()
}

func (e *Ephemeris) Position(t time.Time, b Body) (BodyPos, error) {
	ipl, ok := sweBody[b]
	if !ok {
		return BodyPos{}, fmt.Errorf("astro: unknown body %d", int(b))
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	xx := make([]float64, 6)
	serr := make([]byte, 256)
	if rc := swe.CalcUt(JulianDay(t), ipl, calcFlags, xx, serr); rc < 0 {
		return BodyPos{}, fmt.Errorf("astro: calc %s: %s", b, cstring(serr))
	}

	lon := Norm360(xx[0])
	return BodyPos{
		Body:       b,
		Longitude:  lon,
		Sign:       SignOf(lon),
		Degree:     DegreeInSign(lon),
		Speed:      xx[3],
		Retrograde: xx[3] < 0,
	}, nil
}

func (e *Ephemeris) Positions(t time.Time, bodies ...Body) ([]BodyPos, error) {
	out := make([]BodyPos, 0, len(bodies))
	for _, b := range bodies {
		p, err := e.Position(t, b)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func cstring(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(bytes.TrimSpace(b))
}
```

- [ ] **Step 5: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/astro/ -v
```

Ожидается: PASS всех четырёх тестов.

- [ ] **Step 6: Коммит**

```bash
git add internal/astro
git commit -m "feat(astro): body positions via Swiss Ephemeris with golden tests"
```

---

### Task 3: astro — аспекты и время точного аспекта

**Files:**
- Create: `internal/astro/aspect.go`, `internal/astro/aspect_test.go`

**Interfaces:**
- Consumes: `BodyPos`, `Norm360`, `Ephemeris.Position`, `JulianDay`, `JulianDayToTime` из Task 2
- Produces:
  - `type AspectKind int`, константы `Conjunction, Sextile, Square, Trine, Opposition`, `func (AspectKind) String() string`, `func (AspectKind) Angle() float64`, `func (AspectKind) Orb() float64`
  - `var AllAspectKinds []AspectKind`
  - `type Aspect struct { A, B Body; Kind AspectKind; Orb float64; Applying bool; Exact *time.Time }`
  - `func Separation(a, b float64) float64`
  - `func FindAspects(pos []BodyPos) []Aspect`
  - `func (*Ephemeris) ExactAspectTime(a, b Body, k AspectKind, from, to time.Time) (time.Time, bool, error)`

- [ ] **Step 1: Написать падающий тест**

`internal/astro/aspect_test.go`:

```go
package astro

import (
	"math"
	"testing"
	"time"
)

func TestSeparationTakesShorterArc(t *testing.T) {
	for _, tc := range []struct{ a, b, want float64 }{
		{0, 0, 0},
		{10, 40, 30},
		{350, 10, 20},
		{0, 180, 180},
		{0, 200, 160},
	} {
		if got := Separation(tc.a, tc.b); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("Separation(%.0f, %.0f) = %.5f, want %.5f", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestFindAspectsRespectsOrbs(t *testing.T) {
	// Солнце 0°, Марс 92° — квадрат с орбисом 2° (предел 7°).
	// Юпитер 66° — секстиль к Солнцу с орбисом 6°, что за пределом 5°.
	pos := []BodyPos{
		{Body: Sun, Longitude: 0, Speed: 1},
		{Body: Mars, Longitude: 92, Speed: 0.5},
		{Body: Jupiter, Longitude: 66, Speed: 0.1},
	}

	got := FindAspects(pos)

	var square *Aspect
	for i := range got {
		if got[i].Kind == Sextile {
			t.Fatalf("sextile with 6° orb must be rejected, limit is %.0f", Sextile.Orb())
		}
		if got[i].Kind == Square {
			square = &got[i]
		}
	}
	if square == nil {
		t.Fatal("expected Sun square Mars")
	}
	if math.Abs(square.Orb-2) > 1e-9 {
		t.Errorf("orb = %.5f, want 2", square.Orb)
	}
	if square.A != Sun || square.B != Mars {
		t.Errorf("aspect bodies = %s/%s, want Sun/Mars", square.A, square.B)
	}
}

func TestFindAspectsDetectsApplying(t *testing.T) {
	// Солнце 0° со скоростью 1°/сут, Марс 92° со скоростью 0.5°/сут.
	// Разделение 92° уменьшается к точным 90° — аспект сходящийся.
	applying := FindAspects([]BodyPos{
		{Body: Sun, Longitude: 0, Speed: 1},
		{Body: Mars, Longitude: 92, Speed: 0.5},
	})
	if len(applying) != 1 || !applying[0].Applying {
		t.Fatalf("expected one applying aspect, got %#v", applying)
	}

	// Те же тела, но Марс уходит вперёд быстрее — расходящийся.
	separating := FindAspects([]BodyPos{
		{Body: Sun, Longitude: 0, Speed: 0.2},
		{Body: Mars, Longitude: 92, Speed: 0.9},
	})
	if len(separating) != 1 || separating[0].Applying {
		t.Fatalf("expected one separating aspect, got %#v", separating)
	}
}

func TestExactAspectTimeFindsNewMoon(t *testing.T) {
	e := testEphemeris(t)

	// Новолуние 6 января 2000 около 18:14 UT — соединение Солнца и Луны.
	from := time.Date(2000, 1, 5, 0, 0, 0, 0, time.UTC)
	to := time.Date(2000, 1, 8, 0, 0, 0, 0, time.UTC)

	exact, ok, err := e.ExactAspectTime(Sun, Moon, Conjunction, from, to)
	if err != nil {
		t.Fatalf("ExactAspectTime: %v", err)
	}
	if !ok {
		t.Fatal("expected a conjunction in the window")
	}

	sun, err := e.Position(exact, Sun)
	if err != nil {
		t.Fatalf("Position(Sun): %v", err)
	}
	moon, err := e.Position(exact, Moon)
	if err != nil {
		t.Fatalf("Position(Moon): %v", err)
	}
	if sep := Separation(sun.Longitude, moon.Longitude); sep > arcmin {
		t.Errorf("separation at %s = %.5f°, want < 1 arcmin", exact.Format(time.RFC3339), sep)
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/astro/ -run Aspect -v
```

Ожидается: FAIL со `undefined: Separation`.

- [ ] **Step 3: Реализовать аспекты**

`internal/astro/aspect.go`:

```go
package astro

import (
	"math"
	"time"
)

type AspectKind int

const (
	Conjunction AspectKind = iota
	Sextile
	Square
	Trine
	Opposition
)

var AllAspectKinds = []AspectKind{Conjunction, Sextile, Square, Trine, Opposition}

var aspectMeta = map[AspectKind]struct {
	name  string
	angle float64
	orb   float64
}{
	Conjunction: {"соединение", 0, 8},
	Sextile:     {"секстиль", 60, 5},
	Square:      {"квадрат", 90, 7},
	Trine:       {"трин", 120, 7},
	Opposition:  {"оппозиция", 180, 8},
}

func (k AspectKind) String() string { return aspectMeta[k].name }
func (k AspectKind) Angle() float64 { return aspectMeta[k].angle }
func (k AspectKind) Orb() float64   { return aspectMeta[k].orb }

type Aspect struct {
	A, B     Body       `json:"-"`
	Kind     AspectKind `json:"-"`
	Orb      float64    `json:"orb"`
	Applying bool       `json:"applying"`
	Exact    *time.Time `json:"exact,omitempty"`
}

// Separation возвращает угловое расстояние по кратчайшей дуге, 0..180.
func Separation(a, b float64) float64 {
	d := Norm360(a - b)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// applyingStep — шаг в сутках для оценки, сходится аспект или расходится.
const applyingStep = 0.01

// FindAspects перебирает все пары тел и возвращает аспекты в пределах орбиса.
func FindAspects(pos []BodyPos) []Aspect {
	var out []Aspect
	for i := 0; i < len(pos); i++ {
		for j := i + 1; j < len(pos); j++ {
			a, b := pos[i], pos[j]
			sep := Separation(a.Longitude, b.Longitude)

			for _, k := range AllAspectKinds {
				orb := math.Abs(sep - k.Angle())
				if orb > k.Orb() {
					continue
				}

				later := Separation(
					a.Longitude+a.Speed*applyingStep,
					b.Longitude+b.Speed*applyingStep,
				)
				out = append(out, Aspect{
					A:        a.Body,
					B:        b.Body,
					Kind:     k,
					Orb:      orb,
					Applying: math.Abs(later-k.Angle()) < orb,
				})
				break // одна пара тел даёт максимум один аспект
			}
		}
	}
	return out
}

// WrapTo180 приводит угол в диапазон (-180, 180].
func WrapTo180(x float64) float64 {
	d := Norm360(x)
	if d > 180 {
		d -= 360
	}
	return d
}

// exactSearchSteps — на сколько отрезков делится окно поиска перед бисекцией.
const exactSearchSteps = 96

// maxCrossingJump отсекает ложные пересечения нуля на разрыве WrapTo180:
// к настоящему точному аспекту функция подходит плавно, а на разрыве
// прыгает сразу через 360°.
const maxCrossingJump = 30.0

// ExactAspectTime ищет момент, когда аспект между телами станет точным.
// Возвращает false, если в окне [from, to] точного аспекта нет.
//
// Separation здесь использовать нельзя: она неотрицательна, поэтому для
// соединения (0°) разность никогда не меняет знак и точный аспект не
// находится. Берём разность долгот со знаком и вычитаем угол аспекта.
// Асимметричные аспекты достигаются двумя способами (+90° и −90°),
// поэтому целей две.
func (e *Ephemeris) ExactAspectTime(a, b Body, k AspectKind, from, to time.Time) (time.Time, bool, error) {
	targets := []float64{k.Angle()}
	if k != Conjunction && k != Opposition {
		targets = append(targets, -k.Angle())
	}

	for _, target := range targets {
		f := func(t time.Time) (float64, error) {
			pa, err := e.Position(t, a)
			if err != nil {
				return 0, err
			}
			pb, err := e.Position(t, b)
			if err != nil {
				return 0, err
			}
			return WrapTo180(pa.Longitude - pb.Longitude - target), nil
		}

		step := to.Sub(from) / exactSearchSteps
		lo := from
		loVal, err := f(lo)
		if err != nil {
			return time.Time{}, false, err
		}

		for i := 1; i <= exactSearchSteps; i++ {
			hi := from.Add(time.Duration(i) * step)
			hiVal, err := f(hi)
			if err != nil {
				return time.Time{}, false, err
			}

			crosses := (loVal < 0) != (hiVal < 0)
			smooth := math.Abs(loVal) < maxCrossingJump && math.Abs(hiVal) < maxCrossingJump
			if crosses && smooth {
				exact, err := bisect(f, lo, hi)
				if err != nil {
					return time.Time{}, false, err
				}
				return exact, true, nil
			}
			lo, loVal = hi, hiVal
		}
	}
	return time.Time{}, false, nil
}

// bisect сужает интервал до секунды. f должна менять знак на [lo, hi].
func bisect(f func(time.Time) (float64, error), lo, hi time.Time) (time.Time, error) {
	loVal, err := f(lo)
	if err != nil {
		return time.Time{}, err
	}

	for hi.Sub(lo) > time.Second {
		mid := lo.Add(hi.Sub(lo) / 2)
		midVal, err := f(mid)
		if err != nil {
			return time.Time{}, err
		}
		if (loVal < 0) == (midVal < 0) {
			lo, loVal = mid, midVal
		} else {
			hi = mid
		}
	}
	return lo, nil
}
```

- [ ] **Step 4: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/astro/ -v
```

Ожидается: PASS, включая `TestExactAspectTimeFindsNewMoon`.

- [ ] **Step 5: Коммит**

```bash
git add internal/astro
git commit -m "feat(astro): aspects with orbs, applying detection and exact timing"
```

---

### Task 4: astro — фаза Луны, лунный день, Луна без курса

**Files:**
- Create: `internal/astro/moon.go`, `internal/astro/moon_test.go`

**Interfaces:**
- Consumes: `Ephemeris.Position`, `ExactAspectTime`, `Separation`, `Norm360`, `SignOf`, `bisect` из Task 2 и 3
- Produces:
  - `type Phase int`, константы `NewMoon, WaxingCrescent, FirstQuarter, WaxingGibbous, FullMoon, WaningGibbous, LastQuarter, WaningCrescent`, `func (Phase) String() string`
  - `type TimeRange struct { From, To time.Time }`
  - `type MoonInfo struct { Sign Sign; Degree float64; Phase Phase; Illumination float64; LunarDay int; IngressAt time.Time; NextSign Sign; VoidOfCourse *TimeRange }`
  - `func (*Ephemeris) MoonInfo(t time.Time) (MoonInfo, error)`

- [ ] **Step 1: Написать падающий тест**

`internal/astro/moon_test.go`:

```go
package astro

import (
	"math"
	"testing"
	"time"
)

func TestMoonInfoAtJ2000(t *testing.T) {
	e := testEphemeris(t)

	mi, err := e.MoonInfo(j2000)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}

	if mi.Sign != Scorpio {
		t.Errorf("sign = %s, want Скорпион (Луна на 223.32°)", mi.Sign)
	}
	// Солнце 280.37°, Луна 223.32° — элонгация 302.95°, убывающая Луна.
	if mi.Phase != WaningCrescent {
		t.Errorf("phase = %s, want убывающий серп", mi.Phase)
	}
	if mi.Illumination < 0 || mi.Illumination > 1 {
		t.Errorf("illumination = %.3f, want within [0,1]", mi.Illumination)
	}
	if mi.LunarDay < 1 || mi.LunarDay > 30 {
		t.Errorf("lunar day = %d, want within [1,30]", mi.LunarDay)
	}
}

func TestMoonIngressIsInTheFuture(t *testing.T) {
	e := testEphemeris(t)

	mi, err := e.MoonInfo(j2000)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}

	if !mi.IngressAt.After(j2000) {
		t.Fatalf("ingress %s is not after %s", mi.IngressAt, j2000)
	}
	// Луна проходит знак примерно за 2.5 суток.
	if d := mi.IngressAt.Sub(j2000); d > 3*24*time.Hour {
		t.Fatalf("ingress in %v, want under 3 days", d)
	}
	if mi.NextSign != Sagittarius {
		t.Errorf("next sign = %s, want Стрелец", mi.NextSign)
	}

	pos, err := e.Position(mi.IngressAt.Add(time.Minute), Moon)
	if err != nil {
		t.Fatalf("Position: %v", err)
	}
	if pos.Sign != mi.NextSign {
		t.Errorf("sign right after ingress = %s, want %s", pos.Sign, mi.NextSign)
	}
}

func TestLunarDayGrowsOverTime(t *testing.T) {
	e := testEphemeris(t)

	// 2000-01-06 18:14 UT — новолуние. Сутками позже идёт второй лунный день.
	afterNewMoon := time.Date(2000, 1, 7, 12, 0, 0, 0, time.UTC)
	mi, err := e.MoonInfo(afterNewMoon)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}
	if mi.LunarDay > 3 {
		t.Errorf("lunar day right after new moon = %d, want <= 3", mi.LunarDay)
	}
	if mi.Phase != NewMoon && mi.Phase != WaxingCrescent {
		t.Errorf("phase = %s, want new moon or waxing crescent", mi.Phase)
	}
}

func TestVoidOfCourseWithinCurrentSign(t *testing.T) {
	e := testEphemeris(t)

	mi, err := e.MoonInfo(j2000)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}
	if mi.VoidOfCourse == nil {
		return // допустимо: последний аспект может быть уже позади окна поиска
	}
	if !mi.VoidOfCourse.To.Equal(mi.IngressAt) {
		t.Errorf("VoC ends at %s, want ingress %s", mi.VoidOfCourse.To, mi.IngressAt)
	}
	if !mi.VoidOfCourse.From.Before(mi.VoidOfCourse.To) {
		t.Errorf("VoC range %v is not ordered", *mi.VoidOfCourse)
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/astro/ -run Moon -v
```

Ожидается: FAIL со `undefined: MoonInfo`.

- [ ] **Step 3: Реализовать модуль Луны**

`internal/astro/moon.go`:

```go
package astro

import (
	"math"
	"time"
)

type Phase int

const (
	NewMoon Phase = iota
	WaxingCrescent
	FirstQuarter
	WaxingGibbous
	FullMoon
	WaningGibbous
	LastQuarter
	WaningCrescent
)

var phaseNames = [...]string{
	"новолуние", "растущий серп", "первая четверть", "растущая Луна",
	"полнолуние", "убывающая Луна", "последняя четверть", "убывающий серп",
}

func (p Phase) String() string {
	if int(p) < 0 || int(p) >= len(phaseNames) {
		return "неизвестная фаза"
	}
	return phaseNames[p]
}

type TimeRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type MoonInfo struct {
	Sign         Sign       `json:"-"`
	Degree       float64    `json:"degree"`
	Phase        Phase      `json:"-"`
	Illumination float64    `json:"illumination"`
	LunarDay     int        `json:"lunar_day"`
	IngressAt    time.Time  `json:"ingress_at"`
	NextSign     Sign       `json:"-"`
	VoidOfCourse *TimeRange `json:"void_of_course,omitempty"`
}

// vocAspectBodies — тела, аспекты к которым закрывают период Луны без курса.
// Хирон, Лилит и узел в классическом расчёте не участвуют.
var vocAspectBodies = []Body{Sun, Mercury, Venus, Mars, Jupiter, Saturn, Uranus, Neptune, Pluto}

const (
	// Луна проходит знак примерно за 2.5 суток; 3 суток покрывают любой случай.
	ingressSearchWindow = 3 * 24 * time.Hour
	// Синодический месяц — 29.53 суток; ищем новолуние с запасом.
	newMoonSearchWindow = 31 * 24 * time.Hour
	ingressSearchSteps  = 144
)

func (e *Ephemeris) MoonInfo(t time.Time) (MoonInfo, error) {
	moon, err := e.Position(t, Moon)
	if err != nil {
		return MoonInfo{}, err
	}
	sun, err := e.Position(t, Sun)
	if err != nil {
		return MoonInfo{}, err
	}

	elong := Norm360(moon.Longitude - sun.Longitude)

	mi := MoonInfo{
		Sign:         moon.Sign,
		Degree:       moon.Degree,
		Phase:        phaseOf(elong),
		Illumination: (1 - math.Cos(elong*math.Pi/180)) / 2,
		NextSign:     (moon.Sign + 1) % 12,
	}

	if mi.IngressAt, err = e.moonIngress(t); err != nil {
		return MoonInfo{}, err
	}
	if mi.LunarDay, err = e.lunarDay(t); err != nil {
		return MoonInfo{}, err
	}
	if mi.VoidOfCourse, err = e.voidOfCourse(t, mi.IngressAt); err != nil {
		return MoonInfo{}, err
	}
	return mi, nil
}

// phaseOf делит синодический цикл на восемь равных октантов.
func phaseOf(elongation float64) Phase {
	return Phase(int(Norm360(elongation+22.5)/45) % 8)
}

// moonIngress находит момент входа Луны в следующий знак.
func (e *Ephemeris) moonIngress(t time.Time) (time.Time, error) {
	start, err := e.Position(t, Moon)
	if err != nil {
		return time.Time{}, err
	}
	target := (start.Sign + 1) % 12
	// Долгота куспида следующего знака.
	cusp := float64(target) * 30

	// f меняет знак, когда Луна пересекает куспид. Расстояние до куспида
	// измеряется по кратчайшей дуге со знаком, чтобы избежать разрыва в 0°.
	f := func(at time.Time) (float64, error) {
		p, err := e.Position(at, Moon)
		if err != nil {
			return 0, err
		}
		return WrapTo180(p.Longitude - cusp), nil
	}

	step := ingressSearchWindow / ingressSearchSteps
	lo := t
	loVal, err := f(lo)
	if err != nil {
		return time.Time{}, err
	}

	for i := 1; i <= ingressSearchSteps; i++ {
		hi := t.Add(time.Duration(i) * step)
		hiVal, err := f(hi)
		if err != nil {
			return time.Time{}, err
		}
		if loVal < 0 && hiVal >= 0 {
			return bisect(f, lo, hi)
		}
		lo, loVal = hi, hiVal
	}
	return time.Time{}, nil
}

// lunarDay считает сутки от последнего новолуния, начиная с первого.
func (e *Ephemeris) lunarDay(t time.Time) (int, error) {
	f := func(at time.Time) (float64, error) {
		moon, err := e.Position(at, Moon)
		if err != nil {
			return 0, err
		}
		sun, err := e.Position(at, Sun)
		if err != nil {
			return 0, err
		}
		// Элонгация, приведённая к (-180, 180]. Новолуние — переход через
		// ноль снизу вверх; полнолуние даёт разрыв сверху вниз и не ловится.
		return WrapTo180(moon.Longitude - sun.Longitude), nil
	}

	// Идём назад, пока не найдём последний переход через ноль снизу вверх.
	step := newMoonSearchWindow / ingressSearchSteps
	hi := t
	hiVal, err := f(hi)
	if err != nil {
		return 0, err
	}

	for i := 1; i <= ingressSearchSteps; i++ {
		lo := t.Add(-time.Duration(i) * step)
		loVal, err := f(lo)
		if err != nil {
			return 0, err
		}
		if loVal < 0 && hiVal >= 0 {
			newMoon, err := bisect(f, lo, hi)
			if err != nil {
				return 0, err
			}
			return int(t.Sub(newMoon).Hours()/24) + 1, nil
		}
		hi, hiVal = lo, loVal
	}
	return 0, nil
}

// voidOfCourse возвращает промежуток от последнего точного мажорного аспекта
// Луны до её входа в следующий знак. nil, если аспект в текущем знаке ещё
// предстоит или уже вне окна поиска.
func (e *Ephemeris) voidOfCourse(t, ingress time.Time) (*TimeRange, error) {
	if ingress.IsZero() || !ingress.After(t) {
		return nil, nil
	}

	// Ищем последний точный аспект в окне от начала текущего знака до ингресса.
	from := ingress.Add(-ingressSearchWindow)
	var last time.Time

	for _, b := range vocAspectBodies {
		for _, k := range AllAspectKinds {
			exact, ok, err := e.ExactAspectTime(Moon, b, k, from, ingress)
			if err != nil {
				return nil, err
			}
			if ok && exact.After(last) {
				last = exact
			}
		}
	}

	if last.IsZero() || !last.Before(ingress) {
		return nil, nil
	}
	return &TimeRange{From: last, To: ingress}, nil
}
```

- [ ] **Step 4: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/astro/ -v
```

Ожидается: PASS всех тестов Луны.

- [ ] **Step 5: Коммит**

```bash
git add internal/astro
git commit -m "feat(astro): moon phase, lunar day, ingress and void-of-course"
```

---

### Task 5: astro — восход, закат и сборка снапшота

**Files:**
- Create: `internal/astro/sun.go`, `internal/astro/snapshot.go`, `internal/astro/snapshot_test.go`

**Interfaces:**
- Consumes: всё из Task 2–4
- Produces:
  - `type Location struct { Lat, Lon, Alt float64; TZ *time.Location }`
  - `var Moscow Location`
  - `func (*Ephemeris) RiseSet(date time.Time, loc Location) (rise, set time.Time, err error)`
  - `type Snapshot struct { Date time.Time; Bodies []BodyPos; Aspects []Aspect; Moon MoonInfo; SunRise, SunSet time.Time; Retrogrades []Body }`
  - `func (*Ephemeris) DailySnapshot(date time.Time, loc Location) (Snapshot, error)`

- [ ] **Step 1: Написать падающий тест**

`internal/astro/snapshot_test.go`:

```go
package astro

import (
	"testing"
	"time"
)

func TestRiseSetMatchesMoscowReference(t *testing.T) {
	e := testEphemeris(t)

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	rise, set, err := e.RiseSet(date, Moscow)
	if err != nil {
		t.Fatalf("RiseSet: %v", err)
	}

	gotRise := rise.In(Moscow.TZ).Format("15:04")
	gotSet := set.In(Moscow.TZ).Format("15:04")
	if gotRise != "04:49" {
		t.Errorf("sunrise = %s MSK, want 04:49", gotRise)
	}
	if gotSet != "20:19" {
		t.Errorf("sunset = %s MSK, want 20:19", gotSet)
	}
}

func TestDailySnapshotIsComplete(t *testing.T) {
	e := testEphemeris(t)

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	s, err := e.DailySnapshot(date, Moscow)
	if err != nil {
		t.Fatalf("DailySnapshot: %v", err)
	}

	if len(s.Bodies) != len(AllBodies) {
		t.Errorf("bodies = %d, want %d", len(s.Bodies), len(AllBodies))
	}
	if s.SunRise.IsZero() || s.SunSet.IsZero() {
		t.Error("sunrise/sunset must be populated")
	}
	if !s.SunRise.Before(s.SunSet) {
		t.Error("sunrise must precede sunset")
	}
	if s.Moon.LunarDay < 1 || s.Moon.LunarDay > 30 {
		t.Errorf("lunar day = %d, want within [1,30]", s.Moon.LunarDay)
	}
	// Юпитер, Сатурн, Уран, Нептун и Плутон ретроградны почти половину года,
	// поэтому пустой срез допустим, а вот несогласованность — нет.
	for _, b := range s.Retrogrades {
		for _, p := range s.Bodies {
			if p.Body == b && !p.Retrograde {
				t.Errorf("%s listed as retrograde but speed is %+.5f", b, p.Speed)
			}
		}
	}
}

func TestSnapshotAspectsCarryExactTimeWithinDay(t *testing.T) {
	e := testEphemeris(t)

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	s, err := e.DailySnapshot(date, Moscow)
	if err != nil {
		t.Fatalf("DailySnapshot: %v", err)
	}

	dayEnd := date.Add(24 * time.Hour)
	for _, a := range s.Aspects {
		if a.Exact == nil {
			continue
		}
		if a.Exact.Before(date) || a.Exact.After(dayEnd) {
			t.Errorf("%s %s %s exact at %s, outside the day", a.A, a.Kind, a.B, a.Exact)
		}
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/astro/ -run "RiseSet|Snapshot" -v
```

Ожидается: FAIL со `undefined: Moscow`.

- [ ] **Step 3: Реализовать восход и закат**

`internal/astro/sun.go`:

```go
package astro

import (
	"fmt"
	"time"

	swe "github.com/mshafiee/swephgo"
)

type Location struct {
	Lat float64
	Lon float64
	Alt float64
	TZ  *time.Location
}

// Moscow — опорная точка для постов в канал.
var Moscow = Location{Lat: 55.7558, Lon: 37.6173, Alt: 144, TZ: mustLoad("Europe/Moscow")}

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(fmt.Sprintf("astro: load timezone %s: %v", name, err))
	}
	return loc
}

// Стандартные атмосферные условия для рефракции на горизонте.
const (
	stdPressure = 1013.25
	stdTemp     = 15.0
)

// RiseSet возвращает восход и закат Солнца для суток, начинающихся в date.
func (e *Ephemeris) RiseSet(date time.Time, loc Location) (time.Time, time.Time, error) {
	rise, err := e.riseTrans(date, loc, swe.SeCalcRise)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	set, err := e.riseTrans(date, loc, swe.SeCalcSet)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return rise, set, nil
}

func (e *Ephemeris) riseTrans(date time.Time, loc Location, event int) (time.Time, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	geo := []float64{loc.Lon, loc.Lat, loc.Alt}
	tret := make([]float64, 10)
	serr := make([]byte, 256)

	rc := swe.RiseTrans(
		JulianDay(date), swe.SeSun, nil, swe.SeflgSwieph,
		event|swe.SeBitDiscCenter, geo, stdPressure, stdTemp, tret, serr,
	)
	if rc < 0 {
		return time.Time{}, fmt.Errorf("astro: rise/set: %s", cstring(serr))
	}
	return JulianDayToTime(tret[0]), nil
}
```

- [ ] **Step 4: Реализовать сборку снапшота**

`internal/astro/snapshot.go`:

```go
package astro

import "time"

// Snapshot — полный набор вычисленных фактов о небе за сутки.
// Именно он сериализуется в промпт, поэтому LLM не изобретает астрономию.
type Snapshot struct {
	Date        time.Time `json:"date"`
	Bodies      []BodyPos `json:"bodies"`
	Aspects     []Aspect  `json:"aspects"`
	Moon        MoonInfo  `json:"moon"`
	SunRise     time.Time `json:"sunrise"`
	SunSet      time.Time `json:"sunset"`
	Retrogrades []Body    `json:"-"`
}

// DailySnapshot считает положение неба на полдень указанных суток и
// проставляет время точных аспектов, попадающих внутрь этих суток.
func (e *Ephemeris) DailySnapshot(date time.Time, loc Location) (Snapshot, error) {
	dayStart := date.Truncate(24 * time.Hour)
	noon := dayStart.Add(12 * time.Hour)
	dayEnd := dayStart.Add(24 * time.Hour)

	bodies, err := e.Positions(noon, AllBodies...)
	if err != nil {
		return Snapshot{}, err
	}

	s := Snapshot{Date: dayStart, Bodies: bodies}
	for _, p := range bodies {
		if p.Retrograde {
			s.Retrogrades = append(s.Retrogrades, p.Body)
		}
	}

	s.Aspects = FindAspects(bodies)
	for i := range s.Aspects {
		a := &s.Aspects[i]
		exact, ok, err := e.ExactAspectTime(a.A, a.B, a.Kind, dayStart, dayEnd)
		if err != nil {
			return Snapshot{}, err
		}
		if ok {
			t := exact
			a.Exact = &t
		}
	}

	if s.Moon, err = e.MoonInfo(noon); err != nil {
		return Snapshot{}, err
	}
	if s.SunRise, s.SunSet, err = e.RiseSet(dayStart, loc); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}
```

- [ ] **Step 5: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/astro/ -v
```

Ожидается: PASS всего пакета, включая восход `04:49` и закат `20:19`.

- [ ] **Step 6: Коммит**

```bash
git add internal/astro
git commit -m "feat(astro): sunrise/sunset and daily snapshot assembly"
```

---

### Task 6: store — миграции и репозитории

**Files:**
- Create: `internal/store/migrations/0001_phase1.sql`, `internal/store/store.go`, `internal/store/generations.go`, `internal/store/posts.go`, `internal/store/jobs.go`, `internal/store/store_test.go`

**Interfaces:**
- Consumes: `config.Config.DatabaseURL`
- Produces:
  - `func New(ctx context.Context, dsn string) (*Store, error)`, `func (*Store) Close()`, `func (*Store) Migrate(ctx context.Context) error`
  - `func (*Store) GetGeneration(ctx context.Context, cacheKey string) (json.RawMessage, bool, error)`
  - `func (*Store) SaveGeneration(ctx context.Context, cacheKey, kind, model string, content json.RawMessage) (int64, error)`
  - `func (*Store) CountLLMRequests(ctx context.Context, day time.Time) (int, error)`
  - `func (*Store) IncLLMRequests(ctx context.Context, day time.Time, ok bool) error`
  - `func (*Store) ClaimJob(ctx context.Context, key, kind string, runAt time.Time) (bool, error)`
  - `func (*Store) FinishJob(ctx context.Context, key string, jobErr error) error`
  - `func (*Store) SavePost(ctx context.Context, kind string, scheduledFor time.Time, messageID int, generationID int64) error`

- [ ] **Step 1: Написать миграцию**

`internal/store/migrations/0001_phase1.sql`:

```sql
-- +goose Up
CREATE TABLE astro_snapshots (
    date        DATE PRIMARY KEY,
    payload     JSONB NOT NULL,
    computed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE generations (
    id                BIGSERIAL PRIMARY KEY,
    cache_key         TEXT NOT NULL UNIQUE,
    kind              TEXT NOT NULL,
    model             TEXT NOT NULL,
    content           JSONB NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE posts (
    id            BIGSERIAL PRIMARY KEY,
    kind          TEXT NOT NULL,
    scheduled_for TIMESTAMPTZ NOT NULL,
    published_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    tg_message_id INTEGER NOT NULL,
    generation_id BIGINT REFERENCES generations(id)
);

CREATE TABLE jobs (
    key        TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    run_at     TIMESTAMPTZ NOT NULL,
    status     TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    locked_at  TIMESTAMPTZ
);

CREATE TABLE llm_daily (
    day      DATE PRIMARY KEY,
    requests INTEGER NOT NULL DEFAULT 0,
    ok       INTEGER NOT NULL DEFAULT 0,
    failed   INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE llm_daily, jobs, posts, generations, astro_snapshots;
```

- [ ] **Step 2: Написать падающий тест**

`internal/store/store_test.go`:

```go
package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	s, err := New(ctx, dsn)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestGenerationCacheRoundTrip(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := "test-" + time.Now().Format(time.RFC3339Nano)

	if _, found, err := s.GetGeneration(ctx, key); err != nil || found {
		t.Fatalf("GetGeneration on empty cache: found=%v err=%v", found, err)
	}

	want := json.RawMessage(`{"general":"текст"}`)
	if _, err := s.SaveGeneration(ctx, key, "daily", "m/x:free", want); err != nil {
		t.Fatalf("SaveGeneration: %v", err)
	}

	got, found, err := s.GetGeneration(ctx, key)
	if err != nil || !found {
		t.Fatalf("GetGeneration after save: found=%v err=%v", found, err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if decoded["general"] != "текст" {
		t.Errorf("content = %#v, want general=текст", decoded)
	}
}

func TestClaimJobIsIdempotent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := "daily:" + time.Now().Format(time.RFC3339Nano)

	claimed, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil || !claimed {
		t.Fatalf("first ClaimJob: claimed=%v err=%v", claimed, err)
	}

	again, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil {
		t.Fatalf("second ClaimJob: %v", err)
	}
	if again {
		t.Fatal("second ClaimJob must not claim an already running job")
	}

	if err := s.FinishJob(ctx, key, nil); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}

	afterDone, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil {
		t.Fatalf("ClaimJob after done: %v", err)
	}
	if afterDone {
		t.Fatal("a completed job must never be claimed again")
	}
}

func TestFailedJobCanBeRetried(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	key := "daily-fail:" + time.Now().Format(time.RFC3339Nano)

	if _, err := s.ClaimJob(ctx, key, "daily", time.Now()); err != nil {
		t.Fatalf("ClaimJob: %v", err)
	}
	if err := s.FinishJob(ctx, key, errors.New("llm down")); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}

	retried, err := s.ClaimJob(ctx, key, "daily", time.Now())
	if err != nil {
		t.Fatalf("ClaimJob after failure: %v", err)
	}
	if !retried {
		t.Fatal("a failed job must be claimable again")
	}
}

func TestLLMDailyCounter(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	day := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

	before, err := s.CountLLMRequests(ctx, day)
	if err != nil {
		t.Fatalf("CountLLMRequests: %v", err)
	}
	if err := s.IncLLMRequests(ctx, day, true); err != nil {
		t.Fatalf("IncLLMRequests: %v", err)
	}
	after, err := s.CountLLMRequests(ctx, day)
	if err != nil {
		t.Fatalf("CountLLMRequests: %v", err)
	}
	if after != before+1 {
		t.Errorf("counter = %d, want %d", after, before+1)
	}
}
```

- [ ] **Step 3: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/store/ -v
```

Ожидается: FAIL со `undefined: New`.

- [ ] **Step 4: Подключить зависимости**

```bash
docker compose run --rm dev go get github.com/jackc/pgx/v5/pgxpool github.com/pressly/goose/v3
```

- [ ] **Step 5: Реализовать Store и миграции**

`internal/store/store.go`:

```go
package store

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Store struct {
	pool *pgxpool.Pool
	dsn  string
}

func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	return &Store{pool: pool, dsn: dsn}, nil
}

func (s *Store) Close() { s.pool.Close() }

// Migrate применяет миграции через database/sql — goose требует именно его.
func (s *Store) Migrate(ctx context.Context) error {
	db := stdlib.OpenDB(*s.pool.Config().ConnConfig)
	defer db.Close()

	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("store: dialect: %w", err)
	}
	if err := goose.UpContext(ctx, db, "migrations"); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	return nil
}
```

`internal/store/generations.go`:

```go
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) GetGeneration(ctx context.Context, cacheKey string) (json.RawMessage, bool, error) {
	var content json.RawMessage
	err := s.pool.QueryRow(ctx,
		`SELECT content FROM generations WHERE cache_key = $1`, cacheKey,
	).Scan(&content)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: get generation: %w", err)
	}
	return content, true, nil
}

func (s *Store) SaveGeneration(ctx context.Context, cacheKey, kind, model string, content json.RawMessage) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO generations (cache_key, kind, model, content)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (cache_key) DO UPDATE SET content = EXCLUDED.content
		RETURNING id`,
		cacheKey, kind, model, content,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: save generation: %w", err)
	}
	return id, nil
}

func (s *Store) CountLLMRequests(ctx context.Context, day time.Time) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(requests, 0) FROM llm_daily WHERE day = $1`, day,
	).Scan(&n)

	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: count llm requests: %w", err)
	}
	return n, nil
}

func (s *Store) IncLLMRequests(ctx context.Context, day time.Time, ok bool) error {
	okInc, failInc := 0, 1
	if ok {
		okInc, failInc = 1, 0
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO llm_daily (day, requests, ok, failed)
		VALUES ($1, 1, $2, $3)
		ON CONFLICT (day) DO UPDATE SET
			requests = llm_daily.requests + 1,
			ok       = llm_daily.ok + EXCLUDED.ok,
			failed   = llm_daily.failed + EXCLUDED.failed`,
		day, okInc, failInc)
	if err != nil {
		return fmt.Errorf("store: inc llm requests: %w", err)
	}
	return nil
}
```

`internal/store/jobs.go`:

```go
package store

import (
	"context"
	"fmt"
	"time"
)

// staleLock — после этого срока джоба со статусом running считается брошенной
// упавшим процессом и может быть подхвачена заново.
const staleLock = 30 * time.Minute

// ClaimJob атомарно захватывает джобу. Возвращает false, если джоба уже
// выполнена или прямо сейчас выполняется живым процессом.
func (s *Store) ClaimJob(ctx context.Context, key, kind string, runAt time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO jobs (key, kind, run_at, status, attempts, locked_at)
		VALUES ($1, $2, $3, 'running', 1, now())
		ON CONFLICT (key) DO UPDATE SET
			status    = 'running',
			attempts  = jobs.attempts + 1,
			locked_at = now()
		WHERE jobs.status = 'failed'
		   OR (jobs.status = 'running' AND jobs.locked_at < now() - $4::interval)`,
		key, kind, runAt, staleLock.String())
	if err != nil {
		return false, fmt.Errorf("store: claim job: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) FinishJob(ctx context.Context, key string, jobErr error) error {
	status, msg := "done", (*string)(nil)
	if jobErr != nil {
		status = "failed"
		text := jobErr.Error()
		msg = &text
	}

	_, err := s.pool.Exec(ctx,
		`UPDATE jobs SET status = $2, last_error = $3, locked_at = NULL WHERE key = $1`,
		key, status, msg)
	if err != nil {
		return fmt.Errorf("store: finish job: %w", err)
	}
	return nil
}
```

`internal/store/posts.go`:

```go
package store

import (
	"context"
	"fmt"
	"time"
)

func (s *Store) SavePost(ctx context.Context, kind string, scheduledFor time.Time, messageID int, generationID int64) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO posts (kind, scheduled_for, tg_message_id, generation_id)
		VALUES ($1, $2, $3, $4)`,
		kind, scheduledFor, messageID, generationID)
	if err != nil {
		return fmt.Errorf("store: save post: %w", err)
	}
	return nil
}
```

- [ ] **Step 6: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/store/ -v
```

Ожидается: PASS всех четырёх тестов, в том числе идемпотентности джоб.

- [ ] **Step 7: Коммит**

```bash
git add internal/store go.mod go.sum
git commit -m "feat(store): migrations, generation cache and idempotent job claiming"
```

---

### Task 7: llm — клиент OpenRouter с цепочкой моделей

**Files:**
- Create: `internal/llm/json.go`, `internal/llm/client.go`, `internal/llm/client_test.go`

**Interfaces:**
- Consumes: `config.Config.OpenRouterAPIKey`, `config.Config.OpenRouterModels`
- Produces:
  - `func ExtractJSON(raw string) (json.RawMessage, error)`
  - `type Request struct { System, User, CacheKey string }`
  - `type Response struct { Content json.RawMessage; Model string; Cached bool }`
  - `type Client struct{}`, `func NewClient(apiKey string, models []string, httpClient *http.Client) *Client`
  - `func (*Client) Complete(ctx context.Context, r Request) (Response, error)`
  - `func (c *Client) SetBaseURL(u string)` — только для тестов

- [ ] **Step 1: Написать падающий тест извлечения JSON**

`internal/llm/client_test.go`:

```go
package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractJSONHandlesDirtyOutput(t *testing.T) {
	for name, raw := range map[string]string{
		"plain":        `{"a":1}`,
		"fenced":       "```json\n{\"a\":1}\n```",
		"bare fence":   "```\n{\"a\":1}\n```",
		"with preface": "Конечно! Вот результат:\n{\"a\":1}\nГотово.",
		"nested":       `тест {"a":1,"b":{"c":[1,2]}} хвост`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ExtractJSON(raw)
			if err != nil {
				t.Fatalf("ExtractJSON: %v", err)
			}
			var v map[string]any
			if err := json.Unmarshal(got, &v); err != nil {
				t.Fatalf("result is not valid JSON: %v (%s)", err, got)
			}
			if v["a"] != float64(1) {
				t.Errorf("a = %v, want 1", v["a"])
			}
		})
	}
}

func TestExtractJSONRejectsGarbage(t *testing.T) {
	if _, err := ExtractJSON("никакого джейсона тут нет"); err == nil {
		t.Fatal("expected an error for input without JSON")
	}
}

func TestCompleteFallsBackToNextModel(t *testing.T) {
	var tried []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		tried = append(tried, body.Model)

		if body.Model == "bad/model:free" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"` +
			"```json\\n{\\\"general\\\":\\\"ок\\\"}\\n```" + `"}}]}`))
	}))
	defer srv.Close()

	c := NewClient("key", []string{"bad/model:free", "good/model:free"}, srv.Client())
	c.SetBaseURL(srv.URL)

	resp, err := c.Complete(context.Background(), Request{System: "s", User: "u"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Model != "good/model:free" {
		t.Errorf("model = %s, want good/model:free", resp.Model)
	}
	if len(tried) != 2 || tried[0] != "bad/model:free" {
		t.Errorf("tried = %v, want the bad model first", tried)
	}
	if !strings.Contains(string(resp.Content), "ок") {
		t.Errorf("content = %s, want the extracted JSON", resp.Content)
	}
}

func TestCompleteFailsWhenEveryModelFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewClient("key", []string{"a:free", "b:free"}, srv.Client())
	c.SetBaseURL(srv.URL)

	if _, err := c.Complete(context.Background(), Request{System: "s", User: "u"}); err == nil {
		t.Fatal("expected an error when all models fail")
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/llm/ -v
```

Ожидается: FAIL со `undefined: ExtractJSON`.

- [ ] **Step 3: Реализовать извлечение JSON**

`internal/llm/json.go`:

```go
package llm

import (
	"encoding/json"
	"errors"
	"strings"
)

var errNoJSON = errors.New("llm: no JSON object found in model output")

// ExtractJSON достаёт первый сбалансированный JSON-объект из ответа модели.
// Бесплатные модели часто оборачивают ответ в markdown или добавляют
// вежливую преамбулу, поэтому простой Unmarshal по сырому тексту не годится.
func ExtractJSON(raw string) (json.RawMessage, error) {
	s := strings.TrimSpace(raw)

	// Снимаем markdown-ограждение, если оно есть.
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSpace(s)
	}

	start := strings.IndexByte(s, '{')
	if start < 0 {
		return nil, errNoJSON
	}

	depth, inString, escaped := 0, false, false
	for i := start; i < len(s); i++ {
		ch := s[i]

		if escaped {
			escaped = false
			continue
		}
		switch {
		case ch == '\\' && inString:
			escaped = true
		case ch == '"':
			inString = !inString
		case inString:
			// внутри строки скобки не считаем
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				candidate := json.RawMessage(s[start : i+1])
				if !json.Valid(candidate) {
					return nil, errNoJSON
				}
				return candidate, nil
			}
		}
	}
	return nil, errNoJSON
}
```

- [ ] **Step 4: Реализовать клиент**

`internal/llm/client.go`:

```go
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

const defaultBaseURL = "https://openrouter.ai/api/v1"

type Request struct {
	System   string
	User     string
	CacheKey string
}

type Response struct {
	Content json.RawMessage
	Model   string
	Cached  bool
}

type Client struct {
	apiKey  string
	models  []string
	http    *http.Client
	baseURL string
}

func NewClient(apiKey string, models []string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 120 * time.Second}
	}
	return &Client{apiKey: apiKey, models: models, http: httpClient, baseURL: defaultBaseURL}
}

// SetBaseURL переопределяет адрес API. Нужен только тестам.
func (c *Client) SetBaseURL(u string) { c.baseURL = u }

// Complete проходит по цепочке моделей и возвращает первый валидный ответ.
// Бесплатные модели часто отдают 429 или мусор вместо JSON, поэтому
// фолбэк на следующую модель — штатный путь, а не аварийный.
func (c *Client) Complete(ctx context.Context, r Request) (Response, error) {
	var errs []error

	for _, model := range c.models {
		content, err := c.call(ctx, model, r)
		if err != nil {
			slog.Warn("llm model failed", "model", model, "err", err)
			errs = append(errs, fmt.Errorf("%s: %w", model, err))
			continue
		}
		return Response{Content: content, Model: model}, nil
	}
	return Response{}, fmt.Errorf("llm: every model failed: %w", errors.Join(errs...))
}

func (c *Client) call(ctx context.Context, model string, r Request) (json.RawMessage, error) {
	payload, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": r.System},
			{"role": "user", "content": r.User},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode envelope: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, errors.New("no choices in response")
	}
	return ExtractJSON(parsed.Choices[0].Message.Content)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
```

- [ ] **Step 5: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/llm/ -v
```

Ожидается: PASS всех тестов, включая фолбэк на вторую модель.

- [ ] **Step 6: Коммит**

```bash
git add internal/llm
git commit -m "feat(llm): OpenRouter client with model fallback and JSON extraction"
```

---

### Task 8: llm — лимиты и кэш поверх клиента

**Files:**
- Create: `internal/llm/limiter.go`, `internal/llm/limiter_test.go`
- Modify: `internal/llm/client.go` — добавить интерфейс `Completer`

**Interfaces:**
- Consumes: `Client.Complete` из Task 7; `Store.GetGeneration`, `SaveGeneration`, `CountLLMRequests`, `IncLLMRequests` из Task 6
- Produces:
  - `type Completer interface { Complete(context.Context, Request) (Response, error) }`
  - `type Cache interface { GetGeneration(ctx, key) (json.RawMessage, bool, error); SaveGeneration(ctx, key, kind, model string, content json.RawMessage) (int64, error); CountLLMRequests(ctx, day) (int, error); IncLLMRequests(ctx, day, ok bool) error }`
  - `type Guard struct{}`, `func NewGuard(inner Completer, cache Cache, dailyLimit int, minInterval time.Duration) *Guard`
  - `func (*Guard) Complete(ctx context.Context, r Request) (Response, error)`
  - `var ErrDailyLimit = errors.New(...)`

- [ ] **Step 1: Добавить интерфейс в client.go**

Дописать в конец `internal/llm/client.go`:

```go
// Completer позволяет подменить клиент в тестах и обернуть его лимитером.
type Completer interface {
	Complete(ctx context.Context, r Request) (Response, error)
}

var _ Completer = (*Client)(nil)
```

- [ ] **Step 2: Написать падающий тест**

`internal/llm/limiter_test.go`:

```go
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type fakeCompleter struct {
	calls int
	resp  Response
	err   error
}

func (f *fakeCompleter) Complete(context.Context, Request) (Response, error) {
	f.calls++
	return f.resp, f.err
}

type fakeCache struct {
	stored   map[string]json.RawMessage
	requests int
}

func newFakeCache() *fakeCache {
	return &fakeCache{stored: map[string]json.RawMessage{}}
}

func (c *fakeCache) GetGeneration(_ context.Context, key string) (json.RawMessage, bool, error) {
	v, ok := c.stored[key]
	return v, ok, nil
}

func (c *fakeCache) SaveGeneration(_ context.Context, key, _, _ string, content json.RawMessage) (int64, error) {
	c.stored[key] = content
	return 1, nil
}

func (c *fakeCache) CountLLMRequests(context.Context, time.Time) (int, error) {
	return c.requests, nil
}

func (c *fakeCache) IncLLMRequests(context.Context, time.Time, bool) error {
	c.requests++
	return nil
}

func TestGuardServesFromCacheWithoutCallingModel(t *testing.T) {
	inner := &fakeCompleter{resp: Response{Content: json.RawMessage(`{"a":1}`), Model: "m"}}
	cache := newFakeCache()
	g := NewGuard(inner, cache, 1000, 0)
	ctx := context.Background()
	req := Request{System: "s", User: "u", CacheKey: "k1"}

	first, err := g.Complete(ctx, req)
	if err != nil {
		t.Fatalf("first Complete: %v", err)
	}
	if first.Cached {
		t.Error("first call must not be reported as cached")
	}

	second, err := g.Complete(ctx, req)
	if err != nil {
		t.Fatalf("second Complete: %v", err)
	}
	if !second.Cached {
		t.Error("second call must be served from cache")
	}
	if inner.calls != 1 {
		t.Errorf("model called %d times, want 1", inner.calls)
	}
	if cache.requests != 1 {
		t.Errorf("daily counter = %d, want 1 — cache hits must not count", cache.requests)
	}
}

func TestGuardEnforcesDailyLimit(t *testing.T) {
	inner := &fakeCompleter{resp: Response{Content: json.RawMessage(`{"a":1}`), Model: "m"}}
	cache := newFakeCache()
	cache.requests = 5
	g := NewGuard(inner, cache, 5, 0)

	_, err := g.Complete(context.Background(), Request{System: "s", User: "u", CacheKey: "k2"})
	if !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v, want ErrDailyLimit", err)
	}
	if inner.calls != 0 {
		t.Errorf("model called %d times, want 0 once the limit is reached", inner.calls)
	}
}

func TestGuardSpacesOutCalls(t *testing.T) {
	inner := &fakeCompleter{resp: Response{Content: json.RawMessage(`{"a":1}`), Model: "m"}}
	g := NewGuard(inner, newFakeCache(), 1000, 50*time.Millisecond)
	ctx := context.Background()

	start := time.Now()
	for i, key := range []string{"a", "b", "c"} {
		if _, err := g.Complete(ctx, Request{System: "s", User: "u", CacheKey: key}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	// Первый вызов идёт сразу, следующие два ждут по интервалу.
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Errorf("three calls took %v, want at least 100ms of spacing", elapsed)
	}
}

func TestGuardCountsFailedCalls(t *testing.T) {
	inner := &fakeCompleter{err: errors.New("boom")}
	cache := newFakeCache()
	g := NewGuard(inner, cache, 1000, 0)

	if _, err := g.Complete(context.Background(), Request{CacheKey: "k3"}); err == nil {
		t.Fatal("expected the inner error to propagate")
	}
	if cache.requests != 1 {
		t.Errorf("daily counter = %d, want 1 — a failed attempt still consumes quota", cache.requests)
	}
}
```

- [ ] **Step 3: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/llm/ -run Guard -v
```

Ожидается: FAIL со `undefined: NewGuard`.

- [ ] **Step 4: Реализовать Guard**

`internal/llm/limiter.go`:

```go
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrDailyLimit возвращается, когда суточная квота OpenRouter исчерпана.
var ErrDailyLimit = errors.New("llm: daily request limit reached")

// MinInterval — бесплатные модели ограничены 20 запросами в минуту.
// Три секунды между вызовами держат нас гарантированно ниже потолка.
const MinInterval = 3 * time.Second

type Cache interface {
	GetGeneration(ctx context.Context, key string) (json.RawMessage, bool, error)
	SaveGeneration(ctx context.Context, key, kind, model string, content json.RawMessage) (int64, error)
	CountLLMRequests(ctx context.Context, day time.Time) (int, error)
	IncLLMRequests(ctx context.Context, day time.Time, ok bool) error
}

// Guard оборачивает Completer кэшем и лимитами. Кэш проверяется до квоты:
// повторная генерация того же дня ничего не стоит.
type Guard struct {
	inner       Completer
	cache       Cache
	dailyLimit  int
	minInterval time.Duration

	mu       sync.Mutex
	lastCall time.Time
}

func NewGuard(inner Completer, cache Cache, dailyLimit int, minInterval time.Duration) *Guard {
	return &Guard{inner: inner, cache: cache, dailyLimit: dailyLimit, minInterval: minInterval}
}

func (g *Guard) Complete(ctx context.Context, r Request) (Response, error) {
	if r.CacheKey != "" {
		if content, found, err := g.cache.GetGeneration(ctx, r.CacheKey); err != nil {
			return Response{}, err
		} else if found {
			return Response{Content: content, Cached: true}, nil
		}
	}

	day := time.Now().UTC().Truncate(24 * time.Hour)
	used, err := g.cache.CountLLMRequests(ctx, day)
	if err != nil {
		return Response{}, err
	}
	if used >= g.dailyLimit {
		return Response{}, fmt.Errorf("%w: %d/%d", ErrDailyLimit, used, g.dailyLimit)
	}
	if used*10 >= g.dailyLimit*8 {
		slog.Warn("llm daily quota nearly exhausted", "used", used, "limit", g.dailyLimit)
	}

	if err := g.wait(ctx); err != nil {
		return Response{}, err
	}

	resp, callErr := g.inner.Complete(ctx, r)
	if err := g.cache.IncLLMRequests(ctx, day, callErr == nil); err != nil {
		slog.Error("llm counter update failed", "err", err)
	}
	if callErr != nil {
		return Response{}, callErr
	}

	if r.CacheKey != "" {
		if _, err := g.cache.SaveGeneration(ctx, r.CacheKey, "", resp.Model, resp.Content); err != nil {
			slog.Error("llm cache write failed", "err", err)
		}
	}
	return resp, nil
}

// wait разносит вызовы во времени, чтобы не упереться в минутный лимит.
func (g *Guard) wait(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.minInterval <= 0 {
		g.lastCall = time.Now()
		return nil
	}

	if delay := g.minInterval - time.Since(g.lastCall); delay > 0 && !g.lastCall.IsZero() {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	g.lastCall = time.Now()
	return nil
}
```

- [ ] **Step 5: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/llm/ -v
```

Ожидается: PASS всех тестов пакета.

- [ ] **Step 6: Коммит**

```bash
git add internal/llm
git commit -m "feat(llm): caching guard with daily quota and call spacing"
```

---

### Task 9: render — реестр premium emoji с фолбэком

**Files:**
- Create: `internal/render/emoji.go`, `internal/render/emoji_test.go`

**Interfaces:**
- Consumes: `config.Config.PremiumEmoji`
- Produces:
  - `type Emoji struct { ID, Fallback string }`
  - `var Emojis map[string]Emoji`
  - `type EmojiRenderer struct{}`, `func NewEmojiRenderer(premium bool) *EmojiRenderer`
  - `func (*EmojiRenderer) Render(name string) string`
  - `func (*EmojiRenderer) Disable()`, `func (*EmojiRenderer) Enabled() bool`
  - `func SignEmoji(s astro.Sign) string`

- [ ] **Step 1: Написать падающий тест**

`internal/render/emoji_test.go`:

```go
package render

import (
	"strings"
	"testing"

	"github.com/faustyu/astrologya/internal/astro"
)

func TestRenderPremiumProducesTgEmojiTag(t *testing.T) {
	r := NewEmojiRenderer(true)
	got := r.Render("calendar")

	if !strings.Contains(got, `<tg-emoji emoji-id="5890937706803894250">`) {
		t.Errorf("Render = %q, want a tg-emoji tag with the calendar id", got)
	}
	if !strings.Contains(got, Emojis["calendar"].Fallback) {
		t.Errorf("Render = %q, must wrap the fallback emoji as tag content", got)
	}
}

func TestRenderWithoutPremiumReturnsPlainEmoji(t *testing.T) {
	r := NewEmojiRenderer(false)
	if got := r.Render("calendar"); got != Emojis["calendar"].Fallback {
		t.Errorf("Render = %q, want plain %q", got, Emojis["calendar"].Fallback)
	}
}

func TestDisableSwitchesToFallback(t *testing.T) {
	r := NewEmojiRenderer(true)
	if !r.Enabled() {
		t.Fatal("renderer must start enabled")
	}
	r.Disable()
	if r.Enabled() {
		t.Fatal("Disable must turn premium off")
	}
	if got := r.Render("calendar"); strings.Contains(got, "tg-emoji") {
		t.Errorf("Render after Disable = %q, want a plain emoji", got)
	}
}

func TestUnknownEmojiNameIsSafe(t *testing.T) {
	r := NewEmojiRenderer(true)
	if got := r.Render("no-such-name"); got != "" {
		t.Errorf("Render(unknown) = %q, want empty string", got)
	}
}

func TestEveryZodiacSignHasEmoji(t *testing.T) {
	for s := astro.Aries; s <= astro.Pisces; s++ {
		if SignEmoji(s) == "" {
			t.Errorf("no emoji for sign %s", s)
		}
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/render/ -v
```

Ожидается: FAIL со `undefined: NewEmojiRenderer`.

- [ ] **Step 3: Реализовать реестр**

`internal/render/emoji.go`:

```go
package render

import (
	"fmt"
	"sync/atomic"

	"github.com/faustyu/astrologya/internal/astro"
)

// Emoji связывает premium-эмодзи с обычным аналогом.
// Fallback используется, когда premium недоступен, и одновременно служит
// содержимым тега <tg-emoji> — Telegram показывает его старым клиентам.
type Emoji struct {
	ID       string
	Fallback string
}

// Emojis — ID выданы владельцем канала. Астрологических премиум-эмодзи
// в наборе нет, поэтому знаки зодиака и планеты идут обычными символами.
var Emojis = map[string]Emoji{
	"calendar":   {"5890937706803894250", "📅"},
	"clock":      {"5983150113483134607", "⏰"},
	"time_gone":  {"5775896410780079073", "🕓"},
	"chart_up":   {"5870930636742595124", "📈"},
	"stats":      {"5870921681735781843", "📊"},
	"info":       {"6028435952299413210", "ℹ️"},
	"megaphone":  {"6039422865189638057", "📣"},
	"bell":       {"6039486778597970865", "🔔"},
	"gift":       {"6032644646587338669", "🎁"},
	"celebrate":  {"6041731551845159060", "🎉"},
	"check":      {"5870633910337015697", "✅"},
	"cross":      {"5870657884844462243", "❌"},
	"link":       {"5769289093221454192", "🔗"},
	"pin":        {"6042011682497106307", "📍"},
	"eye":        {"6037397706505195857", "👁"},
	"smile":      {"5870764288364252592", "🙂"},
	"write":      {"5870753782874246579", "✍️"},
	"media":      {"6035128606563241721", "🖼"},
	"bot":        {"6030400221232501136", "🤖"},
	"settings":   {"5870982283724328568", "⚙️"},
	"profile":    {"5870994129244131212", "👤"},
	"people":     {"5870772616305839506", "👥"},
	"coin":       {"5904462880941545555", "🪙"},
	"wallet":     {"5769126056262898415", "👛"},
	"down":       {"5893057118545646106", "🔽"},
}

// signEmoji — стандартные символы зодиака, premium-аналогов не выдано.
var signEmoji = [...]string{
	"♈", "♉", "♊", "♋", "♌", "♍", "♎", "♏", "♐", "♑", "♒", "♓",
}

func SignEmoji(s astro.Sign) string {
	if int(s) < 0 || int(s) >= len(signEmoji) {
		return ""
	}
	return signEmoji[s]
}

// EmojiRenderer печатает premium-эмодзи, пока Telegram их принимает.
// Ботам без купленного на Fragment юзернейма custom emoji запрещены,
// поэтому при первой же ошибке отправки вызывается Disable.
type EmojiRenderer struct {
	premium atomic.Bool
}

func NewEmojiRenderer(premium bool) *EmojiRenderer {
	r := &EmojiRenderer{}
	r.premium.Store(premium)
	return r
}

func (r *EmojiRenderer) Enabled() bool { return r.premium.Load() }
func (r *EmojiRenderer) Disable()      { r.premium.Store(false) }

func (r *EmojiRenderer) Render(name string) string {
	e, ok := Emojis[name]
	if !ok {
		return ""
	}
	if !r.premium.Load() {
		return e.Fallback
	}
	return fmt.Sprintf(`<tg-emoji emoji-id="%s">%s</tg-emoji>`, e.ID, e.Fallback)
}
```

- [ ] **Step 4: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/render/ -v
```

Ожидается: PASS всех пяти тестов.

- [ ] **Step 5: Коммит**

```bash
git add internal/render
git commit -m "feat(render): premium emoji registry with plain-emoji fallback"
```

---

### Task 10: render — HTML главного поста

**Files:**
- Create: `internal/render/daily.go`, `internal/render/daily_test.go`

**Interfaces:**
- Consumes: `astro.Snapshot`, `astro.Sign`, `EmojiRenderer`, `SignEmoji`
- Produces:
  - `type DailyContent struct { General string; Signs [12]string; ColorOfDay string; NumberOfDay int }`
  - `const TelegramMessageLimit = 4096`
  - `func RenderDaily(s astro.Snapshot, c DailyContent, e *EmojiRenderer) (string, error)`
  - `var ErrTooLong = errors.New(...)`

- [ ] **Step 1: Написать падающий тест**

`internal/render/daily_test.go`:

```go
package render

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
)

func testSnapshot() astro.Snapshot {
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	return astro.Snapshot{
		Date:    date,
		SunRise: date.Add(1*time.Hour + 49*time.Minute),
		SunSet:  date.Add(17*time.Hour + 19*time.Minute),
		Moon: astro.MoonInfo{
			Sign:     astro.Sagittarius,
			LunarDay: 14,
			Phase:    astro.WaxingGibbous,
		},
	}
}

func testContent() DailyContent {
	c := DailyContent{General: "Общий фон дня.", ColorOfDay: "индиго", NumberOfDay: 7}
	for i := range c.Signs {
		c.Signs[i] = "Текст для знака."
	}
	return c
}

func TestRenderDailyIncludesAllTwelveSigns(t *testing.T) {
	got, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}

	for s := astro.Aries; s <= astro.Pisces; s++ {
		if !strings.Contains(got, s.String()) {
			t.Errorf("output is missing sign %s", s)
		}
		if !strings.Contains(got, SignEmoji(s)) {
			t.Errorf("output is missing emoji for %s", s)
		}
	}
}

func TestRenderDailyUsesExpandableBlockquote(t *testing.T) {
	got, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}
	if !strings.Contains(got, "<blockquote expandable>") {
		t.Error("signs must be wrapped in an expandable blockquote")
	}
}

func TestRenderDailyShowsFooterFacts(t *testing.T) {
	got, err := RenderDaily(testSnapshot(), testContent(), NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}
	for _, want := range []string{"14", "04:49", "20:19", "индиго", "Стрелец"} {
		if !strings.Contains(got, want) {
			t.Errorf("footer is missing %q", want)
		}
	}
}

func TestRenderDailyEscapesUserText(t *testing.T) {
	c := testContent()
	c.General = "Марс <b>против</b> Сатурна & Луны"

	got, err := RenderDaily(testSnapshot(), c, NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderDaily: %v", err)
	}
	if strings.Contains(got, "<b>против</b>") {
		t.Error("model output must be HTML-escaped, otherwise Telegram rejects the message")
	}
	if !strings.Contains(got, "&amp;") {
		t.Error("ampersand must be escaped")
	}
}

func TestRenderDailyRejectsOverlongText(t *testing.T) {
	c := testContent()
	for i := range c.Signs {
		c.Signs[i] = strings.Repeat("я", 400)
	}

	_, err := RenderDaily(testSnapshot(), c, NewEmojiRenderer(false))
	if !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v, want ErrTooLong", err)
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/render/ -run Daily -v
```

Ожидается: FAIL со `undefined: RenderDaily`.

- [ ] **Step 3: Реализовать рендер**

`internal/render/daily.go`:

```go
package render

import (
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/faustyu/astrologya/internal/astro"
)

// TelegramMessageLimit — жёсткий предел Telegram на длину сообщения.
const TelegramMessageLimit = 4096

var ErrTooLong = errors.New("render: message exceeds the Telegram limit")

type DailyContent struct {
	General     string
	Signs       [12]string
	ColorOfDay  string
	NumberOfDay int
}

var monthsGenitive = [...]string{
	"января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря",
}

// RenderDaily собирает HTML главного поста. Тексты от модели экранируются:
// одна забытая угловая скобка в ответе LLM иначе роняет отправку.
func RenderDaily(s astro.Snapshot, c DailyContent, e *EmojiRenderer) (string, error) {
	local := s.Date.In(astro.Moscow.TZ)

	var b strings.Builder

	fmt.Fprintf(&b, "🔮 <b>%d %s · Луна в %s</b>\n\n",
		local.Day(), monthsGenitive[local.Month()-1], moonSignPrepositional(s.Moon.Sign))

	b.WriteString(html.EscapeString(c.General))
	b.WriteString("\n\n")

	fmt.Fprintf(&b, "%s <b>Твой знак</b>\n", e.Render("down"))
	b.WriteString("<blockquote expandable>")
	for i, text := range c.Signs {
		sign := astro.Sign(i)
		fmt.Fprintf(&b, "%s <b>%s</b> — %s",
			SignEmoji(sign), sign, html.EscapeString(text))
		if i < len(c.Signs)-1 {
			b.WriteString("\n\n")
		}
	}
	b.WriteString("</blockquote>\n\n")

	fmt.Fprintf(&b, "%s %d лунный день · ☀️ %s–%s · 🔢 Число дня: %d · 🎨 Цвет: %s",
		e.Render("clock"),
		s.Moon.LunarDay,
		s.SunRise.In(astro.Moscow.TZ).Format("15:04"),
		s.SunSet.In(astro.Moscow.TZ).Format("15:04"),
		c.NumberOfDay,
		html.EscapeString(c.ColorOfDay),
	)

	out := b.String()
	if n := len([]rune(out)); n > TelegramMessageLimit {
		return "", fmt.Errorf("%w: %d runes", ErrTooLong, n)
	}
	return out, nil
}

// moonSignPrepositional — «Луна в Стрельце», а не «Луна в Стрелец».
var prepositional = map[astro.Sign]string{
	astro.Aries: "Овне", astro.Taurus: "Тельце", astro.Gemini: "Близнецах",
	astro.Cancer: "Раке", astro.Leo: "Льве", astro.Virgo: "Деве",
	astro.Libra: "Весах", astro.Scorpio: "Скорпионе", astro.Sagittarius: "Стрельце",
	astro.Capricorn: "Козероге", astro.Aquarius: "Водолее", astro.Pisces: "Рыбах",
}

func moonSignPrepositional(s astro.Sign) string {
	if v, ok := prepositional[s]; ok {
		return v
	}
	return s.String()
}
```

- [ ] **Step 4: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/render/ -v
```

Ожидается: PASS, в том числе экранирования и проверки лимита.

Примечание: `TestRenderDailyShowsFooterFacts` ожидает `04:49`, потому что тестовый снапшот задаёт восход как UTC + 1:49, что в московской зоне даёт 04:49.

- [ ] **Step 5: Коммит**

```bash
git add internal/render
git commit -m "feat(render): daily post HTML with escaping and length guard"
```

---

### Task 11: content — промпт и пайплайн ежедневного поста

**Files:**
- Create: `internal/content/prompt.go`, `internal/content/daily.go`, `internal/content/daily_test.go`

**Interfaces:**
- Consumes: `astro.Snapshot`, `llm.Completer`, `llm.Request`, `render.DailyContent`
- Produces:
  - `func FormatSnapshot(s astro.Snapshot) string`
  - `const SystemPrompt string`
  - `func CacheKey(kind string, s astro.Snapshot) string`
  - `type Generator struct{}`, `func NewGenerator(c llm.Completer) *Generator`
  - `func (*Generator) Daily(ctx context.Context, s astro.Snapshot) (render.DailyContent, error)`
  - `func FallbackContent(s astro.Snapshot) render.DailyContent`

- [ ] **Step 1: Написать падающий тест**

`internal/content/daily_test.go`:

```go
package content

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
)

func testSnapshot() astro.Snapshot {
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	exact := date.Add(11*time.Hour + 20*time.Minute)
	return astro.Snapshot{
		Date: date,
		Bodies: []astro.BodyPos{
			{Body: astro.Sun, Longitude: 136.2, Sign: astro.Leo, Degree: 16.2, Speed: 0.95},
			{Body: astro.Moon, Longitude: 251.4, Sign: astro.Sagittarius, Degree: 11.4, Speed: 12.1},
			{Body: astro.Saturn, Longitude: 5.5, Sign: astro.Aries, Degree: 5.5, Speed: -0.03, Retrograde: true},
		},
		Aspects: []astro.Aspect{
			{A: astro.Moon, B: astro.Saturn, Kind: astro.Square, Orb: 1.2, Applying: true, Exact: &exact},
		},
		Moon:        astro.MoonInfo{Sign: astro.Sagittarius, LunarDay: 14, Phase: astro.WaxingGibbous, Illumination: 0.82},
		SunRise:     date.Add(1*time.Hour + 49*time.Minute),
		SunSet:      date.Add(17*time.Hour + 19*time.Minute),
		Retrogrades: []astro.Body{astro.Saturn},
	}
}

func TestFormatSnapshotStatesRealFacts(t *testing.T) {
	got := FormatSnapshot(testSnapshot())

	for _, want := range []string{
		"Солнце", "Лев", "Луна", "Стрелец", "Сатурн", "ретроградн",
		"квадрат", "14:20", "14 лунный день",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("snapshot text is missing %q\n---\n%s", want, got)
		}
	}
}

func TestCacheKeyIsStableAndSnapshotDependent(t *testing.T) {
	s := testSnapshot()
	if CacheKey("daily", s) != CacheKey("daily", s) {
		t.Error("CacheKey must be deterministic")
	}

	other := testSnapshot()
	other.Moon.LunarDay = 15
	if CacheKey("daily", s) == CacheKey("daily", other) {
		t.Error("a different snapshot must produce a different cache key")
	}
	if CacheKey("daily", s) == CacheKey("evening", s) {
		t.Error("a different kind must produce a different cache key")
	}
}

type stubCompleter struct {
	content string
	lastReq llm.Request
}

func (s *stubCompleter) Complete(_ context.Context, r llm.Request) (llm.Response, error) {
	s.lastReq = r
	return llm.Response{Content: json.RawMessage(s.content), Model: "stub"}, nil
}

func validPayload() string {
	signs := make([]string, 12)
	for i := range signs {
		signs[i] = `"текст"`
	}
	return `{"general":"фон","color":"индиго","number":7,"signs":[` +
		strings.Join(signs, ",") + `]}`
}

func TestDailyParsesModelOutput(t *testing.T) {
	stub := &stubCompleter{content: validPayload()}
	g := NewGenerator(stub)

	got, err := g.Daily(context.Background(), testSnapshot())
	if err != nil {
		t.Fatalf("Daily: %v", err)
	}
	if got.General != "фон" || got.ColorOfDay != "индиго" || got.NumberOfDay != 7 {
		t.Errorf("content = %#v", got)
	}
	for i, s := range got.Signs {
		if s == "" {
			t.Errorf("sign %d is empty", i)
		}
	}
	if !strings.Contains(stub.lastReq.User, "Сатурн") {
		t.Error("the prompt must carry the computed snapshot")
	}
	if stub.lastReq.CacheKey == "" {
		t.Error("the request must carry a cache key")
	}
}

func TestDailyRejectsWrongSignCount(t *testing.T) {
	g := NewGenerator(&stubCompleter{content: `{"general":"ф","color":"с","number":1,"signs":["a","b"]}`})

	if _, err := g.Daily(context.Background(), testSnapshot()); err == nil {
		t.Fatal("expected an error when the model returns fewer than 12 signs")
	}
}

func TestFallbackContentIsUsableWithoutLLM(t *testing.T) {
	c := FallbackContent(testSnapshot())

	if c.General == "" {
		t.Error("fallback must describe the sky")
	}
	if !strings.Contains(c.General, "Стрелец") && !strings.Contains(c.General, "Стрельце") {
		t.Errorf("fallback must mention the moon sign: %q", c.General)
	}
	for i, s := range c.Signs {
		if s == "" {
			t.Errorf("fallback sign %d is empty", i)
		}
	}
}
```

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/content/ -v
```

Ожидается: FAIL со `undefined: FormatSnapshot`.

- [ ] **Step 3: Реализовать форматирование снапшота и промпт**

`internal/content/prompt.go`:

```go
package content

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/faustyu/astrologya/internal/astro"
)

// SystemPrompt задаёт голос канала и жёсткие рамки.
// Астрономию модель не считает — она приходит готовой в пользовательском
// сообщении, и переписывать её запрещено.
const SystemPrompt = `Ты пишешь ежедневный гороскоп для русскоязычного Telegram-канала.

ГОЛОС
— Обращайся на «ты». Тепло, уверенно, по-человечески.
— Без пафоса вроде «звёзды велят» и без канцелярита.
— Конкретика вместо воды. Плохо: «будьте осторожны в делах».
  Хорошо: «не подписывай ничего до 15:00».

ФАКТЫ
— Положение планет, аспекты и время дано в запросе. Это реальный расчёт.
— Использовать только эти данные. Ничего не выдумывать и не менять.
— В общем фоне назови главный аспект дня прямым текстом с точным временем.
— В блоке знака упомяни управителя знака, если он участвует в аспектах дня.

ЗАПРЕЩЕНО
— Медицинские диагнозы и советы по лечению.
— Конкретные советы покупать или продавать что-либо.
— Предсказания смерти, болезней и беременности.
  Здоровье и деньги — только на уровне энергии и настроя.

ФОРМАТ
Верни строго JSON без markdown и без пояснений:
{
  "general": "2-3 предложения общего фона дня",
  "color":   "цвет дня одним словом",
  "number":  число дня от 1 до 9,
  "signs":   ["текст для Овна", ... ровно 12 строк в порядке зодиака]
}
Каждый текст знака — 2-3 предложения, 180-250 символов:
что происходит → конкретный совет → чего избегать или удачное время.`

// FormatSnapshot превращает расчёт в текст для промпта.
func FormatSnapshot(s astro.Snapshot) string {
	tz := astro.Moscow.TZ
	var b strings.Builder

	fmt.Fprintf(&b, "Дата: %s\n\n", s.Date.In(tz).Format("02.01.2006"))

	b.WriteString("ПОЛОЖЕНИЕ ТЕЛ:\n")
	for _, p := range s.Bodies {
		fmt.Fprintf(&b, "- %s: %s %.1f°", p.Body, p.Sign, p.Degree)
		if p.Retrograde {
			b.WriteString(", ретроградный")
		}
		b.WriteString("\n")
	}

	if len(s.Aspects) > 0 {
		b.WriteString("\nАСПЕКТЫ:\n")
		for _, a := range s.Aspects {
			fmt.Fprintf(&b, "- %s %s %s, орбис %.1f°", a.A, a.Kind, a.B, a.Orb)
			if a.Applying {
				b.WriteString(", сходящийся")
			}
			if a.Exact != nil {
				fmt.Fprintf(&b, ", точный в %s", a.Exact.In(tz).Format("15:04"))
			}
			b.WriteString("\n")
		}
	}

	fmt.Fprintf(&b, "\nЛУНА: %s, %s, %d лунный день, освещённость %.0f%%\n",
		s.Moon.Sign, s.Moon.Phase, s.Moon.LunarDay, s.Moon.Illumination*100)

	if s.Moon.VoidOfCourse != nil {
		fmt.Fprintf(&b, "Луна без курса: с %s до %s\n",
			s.Moon.VoidOfCourse.From.In(tz).Format("15:04"),
			s.Moon.VoidOfCourse.To.In(tz).Format("15:04"))
	}

	fmt.Fprintf(&b, "СОЛНЦЕ: восход %s, закат %s\n",
		s.SunRise.In(tz).Format("15:04"), s.SunSet.In(tz).Format("15:04"))

	if len(s.Retrogrades) > 0 {
		names := make([]string, len(s.Retrogrades))
		for i, body := range s.Retrogrades {
			names[i] = body.String()
		}
		fmt.Fprintf(&b, "РЕТРОГРАДНЫЕ: %s\n", strings.Join(names, ", "))
	}
	return b.String()
}

// CacheKey привязывает генерацию к содержимому расчёта, а не только к дате:
// пересчёт с изменившимися данными даст новый ключ и новую генерацию.
func CacheKey(kind string, s astro.Snapshot) string {
	sum := sha256.Sum256([]byte(kind + "|v1|" + FormatSnapshot(s)))
	return kind + ":" + hex.EncodeToString(sum[:16])
}
```

- [ ] **Step 4: Реализовать генератор**

`internal/content/daily.go`:

```go
package content

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

type Generator struct {
	llm llm.Completer
}

func NewGenerator(c llm.Completer) *Generator { return &Generator{llm: c} }

type dailyPayload struct {
	General string   `json:"general"`
	Color   string   `json:"color"`
	Number  int      `json:"number"`
	Signs   []string `json:"signs"`
}

// Daily генерирует все 12 знаков одним вызовом модели — это один запрос
// вместо двенадцати, что критично при суточной квоте.
func (g *Generator) Daily(ctx context.Context, s astro.Snapshot) (render.DailyContent, error) {
	resp, err := g.llm.Complete(ctx, llm.Request{
		System:   SystemPrompt,
		User:     FormatSnapshot(s),
		CacheKey: CacheKey("daily", s),
	})
	if err != nil {
		return render.DailyContent{}, err
	}

	var p dailyPayload
	if err := json.Unmarshal(resp.Content, &p); err != nil {
		return render.DailyContent{}, fmt.Errorf("content: decode daily payload: %w", err)
	}
	if len(p.Signs) != 12 {
		return render.DailyContent{}, fmt.Errorf("content: got %d signs, want 12", len(p.Signs))
	}
	if p.General == "" {
		return render.DailyContent{}, fmt.Errorf("content: empty general text")
	}

	out := render.DailyContent{
		General:     p.General,
		ColorOfDay:  p.Color,
		NumberOfDay: p.Number,
	}
	for i, text := range p.Signs {
		if text == "" {
			return render.DailyContent{}, fmt.Errorf("content: sign %d is empty", i)
		}
		out.Signs[i] = text
	}
	return out, nil
}

// FallbackContent собирает пост без участия LLM. Астрономия посчитана
// локально и доступна всегда, поэтому при отказе модели канал не молчит.
func FallbackContent(s astro.Snapshot) render.DailyContent {
	c := render.DailyContent{
		General: fmt.Sprintf(
			"Сегодня Луна в знаке %s, %d лунный день, освещённость %.0f%%. "+
				"День для спокойных дел и внимательности к деталям.",
			s.Moon.Sign, s.Moon.LunarDay, s.Moon.Illumination*100),
		ColorOfDay:  "серебристый",
		NumberOfDay: s.Moon.LunarDay%9 + 1,
	}

	for i := range c.Signs {
		c.Signs[i] = fmt.Sprintf(
			"Луна идёт по знаку %s — фон дня общий для всех. "+
				"Занимайся тем, что уже начато, новых обязательств лучше не брать.",
			s.Moon.Sign)
	}
	return c
}
```

- [ ] **Step 5: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/content/ -v
```

Ожидается: PASS всех шести тестов.

- [ ] **Step 6: Коммит**

```bash
git add internal/content
git commit -m "feat(content): daily prompt, snapshot formatting and LLM-free fallback"
```

---

### Task 12: bot и scheduler — публикация с идемпотентностью

**Files:**
- Create: `internal/bot/publisher.go`, `internal/bot/publisher_test.go`, `internal/scheduler/scheduler.go`
- Modify: `cmd/bot/main.go`

**Interfaces:**
- Consumes: всё предыдущее
- Produces:
  - `type Sender interface { SendHTML(ctx context.Context, chatID string, text string) (messageID int, err error) }`
  - `type TelegramSender struct{}`, `func NewTelegramSender(bot *telego.Bot) *TelegramSender`
  - `type Publisher struct{}`, `func NewPublisher(...) *Publisher`
  - `func (*Publisher) PublishDaily(ctx context.Context, date time.Time) error`
  - `func (*Scheduler) Start(ctx context.Context) error`, `func (*Scheduler) Stop()`

- [ ] **Step 1: Написать падающий тест публикации**

`internal/bot/publisher_test.go`:

```go
package bot

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

type fakeSender struct {
	sent   []string
	fail   error
	nextID int
}

func (f *fakeSender) SendHTML(_ context.Context, _ string, text string) (int, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	f.sent = append(f.sent, text)
	f.nextID++
	return f.nextID, nil
}

type fakeJobs struct {
	claimed map[string]bool
	posts   int
}

func (j *fakeJobs) ClaimJob(_ context.Context, key, _ string, _ time.Time) (bool, error) {
	if j.claimed == nil {
		j.claimed = map[string]bool{}
	}
	if j.claimed[key] {
		return false, nil
	}
	j.claimed[key] = true
	return true, nil
}

func (j *fakeJobs) FinishJob(context.Context, string, error) error { return nil }

func (j *fakeJobs) SavePost(context.Context, string, time.Time, int, int64) error {
	j.posts++
	return nil
}

type okCompleter struct{}

func (okCompleter) Complete(context.Context, llm.Request) (llm.Response, error) {
	signs := make([]string, 12)
	for i := range signs {
		signs[i] = `"короткий текст для знака"`
	}
	return llm.Response{
		Content: json.RawMessage(`{"general":"фон дня","color":"индиго","number":7,"signs":[` +
			strings.Join(signs, ",") + `]}`),
		Model: "stub",
	}, nil
}

type deadCompleter struct{}

func (deadCompleter) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{}, errors.New("all models failed")
}

func newTestPublisher(t *testing.T, c llm.Completer, s Sender, j Jobs) *Publisher {
	t.Helper()
	ephe := testEphemerisOrSkip(t)
	return NewPublisher(ephe, content.NewGenerator(c), render.NewEmojiRenderer(false), s, j,
		"@test_channel", func(string) {})
}

func TestPublishDailySendsOnce(t *testing.T) {
	sender := &fakeSender{}
	jobs := &fakeJobs{}
	p := newTestPublisher(t, okCompleter{}, sender, jobs)
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)

	if err := p.PublishDaily(context.Background(), date); err != nil {
		t.Fatalf("PublishDaily: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.sent))
	}
	if !strings.Contains(sender.sent[0], "фон дня") {
		t.Error("generated text is missing from the post")
	}
	if jobs.posts != 1 {
		t.Errorf("saved %d posts, want 1", jobs.posts)
	}
}

func TestPublishDailyIsIdempotent(t *testing.T) {
	sender := &fakeSender{}
	jobs := &fakeJobs{}
	p := newTestPublisher(t, okCompleter{}, sender, jobs)
	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()

	if err := p.PublishDaily(ctx, date); err != nil {
		t.Fatalf("first PublishDaily: %v", err)
	}
	if err := p.PublishDaily(ctx, date); err != nil {
		t.Fatalf("second PublishDaily: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want exactly 1 — a restart must not repost", len(sender.sent))
	}
}

func TestPublishDailyFallsBackWhenLLMIsDead(t *testing.T) {
	sender := &fakeSender{}
	var alerts []string
	ephe := testEphemerisOrSkip(t)
	p := NewPublisher(ephe, content.NewGenerator(deadCompleter{}), render.NewEmojiRenderer(false),
		sender, &fakeJobs{}, "@test_channel", func(msg string) { alerts = append(alerts, msg) })

	date := time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC)
	if err := p.PublishDaily(context.Background(), date); err != nil {
		t.Fatalf("PublishDaily must not fail when falling back: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1 — the day must not be skipped", len(sender.sent))
	}
	if !strings.Contains(sender.sent[0], "лунный день") {
		t.Error("fallback post must still carry the computed astronomy")
	}
	if len(alerts) == 0 {
		t.Error("an LLM failure must raise an admin alert")
	}
}

func testEphemerisOrSkip(t *testing.T) *astro.Ephemeris {
	t.Helper()
	path := os.Getenv("SWE_EPHE_PATH")
	if path == "" {
		t.Skip("SWE_EPHE_PATH not set; run tests inside Docker")
	}
	e := astro.NewEphemeris(path)
	t.Cleanup(e.Close)
	return e
}
```

Импорты файла: `context`, `encoding/json`, `errors`, `os`, `strings`, `testing`, `time`, плюс внутренние пакеты `astro`, `content`, `llm`, `render`.

- [ ] **Step 2: Убедиться, что тест падает**

```bash
docker compose run --rm dev go test ./internal/bot/ -v
```

Ожидается: FAIL со `undefined: NewPublisher`.

- [ ] **Step 3: Реализовать publisher**

`internal/bot/publisher.go`:

```go
package bot

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/render"
)

type Sender interface {
	SendHTML(ctx context.Context, chatID, text string) (int, error)
}

// Jobs — та часть Store, которая нужна публикатору.
type Jobs interface {
	ClaimJob(ctx context.Context, key, kind string, runAt time.Time) (bool, error)
	FinishJob(ctx context.Context, key string, jobErr error) error
	SavePost(ctx context.Context, kind string, scheduledFor time.Time, messageID int, generationID int64) error
}

// AlertFunc доставляет сообщение админу в личку.
type AlertFunc func(string)

type Publisher struct {
	ephe    *astro.Ephemeris
	gen     *content.Generator
	emoji   *render.EmojiRenderer
	sender  Sender
	jobs    Jobs
	channel string
	alert   AlertFunc
}

func NewPublisher(
	ephe *astro.Ephemeris,
	gen *content.Generator,
	emoji *render.EmojiRenderer,
	sender Sender,
	jobs Jobs,
	channel string,
	alert AlertFunc,
) *Publisher {
	return &Publisher{ephe: ephe, gen: gen, emoji: emoji, sender: sender,
		jobs: jobs, channel: channel, alert: alert}
}

// PublishDaily считает небо, генерирует тексты и постит в канал.
// Ключ джобы детерминирован, поэтому перезапуск процесса не даёт второй пост.
func (p *Publisher) PublishDaily(ctx context.Context, date time.Time) error {
	day := date.Truncate(24 * time.Hour)
	key := "daily:" + day.Format("2006-01-02")

	claimed, err := p.jobs.ClaimJob(ctx, key, "daily", day)
	if err != nil {
		return err
	}
	if !claimed {
		slog.Info("daily post already handled", "key", key)
		return nil
	}

	err = p.publishDaily(ctx, day)
	if finErr := p.jobs.FinishJob(ctx, key, err); finErr != nil {
		slog.Error("finish job failed", "key", key, "err", finErr)
	}
	return err
}

func (p *Publisher) publishDaily(ctx context.Context, day time.Time) error {
	snapshot, err := p.ephe.DailySnapshot(day, astro.Moscow)
	if err != nil {
		p.alert(fmt.Sprintf("Расчёт эфемерид упал на %s: %v", day.Format("02.01.2006"), err))
		return fmt.Errorf("bot: snapshot: %w", err)
	}

	// Отказ модели не отменяет пост: астрономия посчитана локально.
	daily, err := p.gen.Daily(ctx, snapshot)
	if err != nil {
		p.alert(fmt.Sprintf("LLM недоступна на %s (%v). Публикую резервный текст.",
			day.Format("02.01.2006"), err))
		slog.Warn("falling back to template content", "err", err)
		daily = content.FallbackContent(snapshot)
	}

	text, err := render.RenderDaily(snapshot, daily, p.emoji)
	if err != nil {
		p.alert(fmt.Sprintf("Рендер поста упал на %s: %v", day.Format("02.01.2006"), err))
		return fmt.Errorf("bot: render: %w", err)
	}

	messageID, err := p.sender.SendHTML(ctx, p.channel, text)
	if err != nil {
		// Custom emoji запрещены ботам без юзернейма с Fragment.
		// Отключаем их навсегда и пробуем ещё раз обычными символами.
		if p.emoji.Enabled() {
			slog.Warn("send failed with premium emoji; disabling them", "err", err)
			p.emoji.Disable()
			p.alert("Premium-эмодзи отклонены Telegram, переключился на обычные.")

			if text, err = render.RenderDaily(snapshot, daily, p.emoji); err != nil {
				return fmt.Errorf("bot: re-render: %w", err)
			}
			messageID, err = p.sender.SendHTML(ctx, p.channel, text)
		}
		if err != nil {
			p.alert(fmt.Sprintf("Не смог опубликовать пост на %s: %v",
				day.Format("02.01.2006"), err))
			return fmt.Errorf("bot: send: %w", err)
		}
	}

	if err := p.jobs.SavePost(ctx, "daily", day, messageID, 0); err != nil {
		slog.Error("save post failed", "err", err)
	}
	slog.Info("daily post published", "date", day.Format("2006-01-02"), "message_id", messageID)
	return nil
}

// TelegramSender — боевая реализация Sender поверх telego.
type TelegramSender struct{ bot *telego.Bot }

func NewTelegramSender(b *telego.Bot) *TelegramSender { return &TelegramSender{bot: b} }

func (s *TelegramSender) SendHTML(ctx context.Context, chatID, text string) (int, error) {
	msg, err := s.bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:    telego.ChatID{Username: chatID},
		Text:      text,
		ParseMode: telego.ModeHTML,
		LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
	})
	if err != nil {
		return 0, err
	}
	return msg.MessageID, nil
}
```

- [ ] **Step 4: Проверить, что тесты проходят**

```bash
docker compose run --rm dev go test ./internal/bot/ -v
```

Ожидается: PASS, включая идемпотентность и фолбэк без LLM.

- [ ] **Step 5: Реализовать планировщик**

`internal/scheduler/scheduler.go`:

```go
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Task — единица работы, привязанная к суткам.
type Task func(ctx context.Context, date time.Time) error

type Scheduler struct {
	cron *cron.Cron
	tz   *time.Location
}

func New(tz *time.Location) *Scheduler {
	return &Scheduler{
		cron: cron.New(cron.WithLocation(tz)),
		tz:   tz,
	}
}

// AddDaily принимает время в формате "08:00".
func (s *Scheduler) AddDaily(ctx context.Context, name, hhmm string, task Task) error {
	h, m, err := parseHHMM(hhmm)
	if err != nil {
		return fmt.Errorf("scheduler: %s: %w", name, err)
	}

	spec := fmt.Sprintf("%d %d * * *", m, h)
	_, err = s.cron.AddFunc(spec, func() {
		date := time.Now().In(s.tz).Truncate(24 * time.Hour)
		slog.Info("scheduled task fired", "name", name, "date", date.Format("2006-01-02"))
		if err := task(ctx, date); err != nil {
			slog.Error("scheduled task failed", "name", name, "err", err)
		}
	})
	if err != nil {
		return fmt.Errorf("scheduler: add %s: %w", name, err)
	}
	return nil
}

func (s *Scheduler) Start() { s.cron.Start() }

func (s *Scheduler) Stop(ctx context.Context) {
	stopped := s.cron.Stop()
	select {
	case <-stopped.Done():
	case <-ctx.Done():
	}
}

func parseHHMM(v string) (int, int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(v))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid time %q, want HH:MM: %w", v, err)
	}
	return t.Hour(), t.Minute(), nil
}
```

- [ ] **Step 6: Собрать main**

`cmd/bot/main.go`:

```go
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mymmrac/telego"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/bot"
	"github.com/faustyu/astrologya/internal/config"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
	"github.com/faustyu/astrologya/internal/scheduler"
	"github.com/faustyu/astrologya/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.Migrate(ctx); err != nil {
		return err
	}

	ephe := astro.NewEphemeris(cfg.SwePhePath)
	defer ephe.Close()

	tgBot, err := telego.NewBot(cfg.TelegramBotToken, telego.WithDefaultDebugLogger())
	if err != nil {
		return err
	}

	alert := func(msg string) {
		if cfg.AdminTelegramID == 0 {
			return
		}
		_, err := tgBot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: cfg.AdminTelegramID},
			Text:   msg,
		})
		if err != nil {
			slog.Error("admin alert failed", "err", err)
		}
	}

	guard := llm.NewGuard(
		llm.NewClient(cfg.OpenRouterAPIKey, cfg.OpenRouterModels, nil),
		st, cfg.OpenRouterDailyLimit, llm.MinInterval,
	)

	publisher := bot.NewPublisher(
		ephe,
		content.NewGenerator(guard),
		render.NewEmojiRenderer(cfg.PremiumEmoji),
		bot.NewTelegramSender(tgBot),
		st,
		cfg.TelegramChannel,
		alert,
	)

	sch := scheduler.New(astro.Moscow.TZ)
	if err := sch.AddDaily(ctx, "daily", cfg.PostTimeDaily, publisher.PublishDaily); err != nil {
		return err
	}
	sch.Start()

	slog.Info("bot started", "channel", cfg.TelegramChannel, "post_time", cfg.PostTimeDaily)
	alert("Бот запущен. Ежедневный пост в " + cfg.PostTimeDaily + " MSK.")

	<-ctx.Done()
	slog.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sch.Stop(shutdownCtx)
	return nil
}
```

- [ ] **Step 7: Подключить оставшиеся зависимости и прогнать всё**

```bash
docker compose run --rm dev go get github.com/mymmrac/telego github.com/robfig/cron/v3
docker compose run --rm dev go mod tidy
docker compose run --rm dev go vet ./...
docker compose run --rm dev go test ./... -v
```

Ожидается: `go vet` без замечаний, PASS всех пакетов.

- [ ] **Step 8: Коммит**

```bash
git add internal cmd go.mod go.sum
git commit -m "feat: idempotent daily channel publishing with scheduler and fallback"
```

---

### Task 13: Живой прогон

Проверка на настоящем боте и настоящем канале. Автотестами это не заменяется: ограничение Fragment на custom emoji проявляется только в бою.

**Files:**
- Modify: `cmd/bot/main.go` — добавить флаг ручного запуска

- [ ] **Step 1: Добавить одноразовый запуск публикации**

Вставить в `run()` сразу после создания `publisher`:

```go
	// Ручной прогон: PUBLISH_NOW=1 публикует пост сразу и завершает процесс.
	if os.Getenv("PUBLISH_NOW") == "1" {
		return publisher.PublishDaily(ctx, time.Now().In(astro.Moscow.TZ))
	}
```

- [ ] **Step 2: Заполнить .env боевыми значениями**

Токен взять новый — старый отозван через `/revoke` у @BotFather. Модели вписать те, что выбраны на OpenRouter, через запятую.

- [ ] **Step 3: Добавить бота в канал администратором**

В @astrologyanescam выдать боту право публиковать сообщения.

- [ ] **Step 4: Прогнать публикацию вручную**

```bash
docker compose run --rm -e PUBLISH_NOW=1 bot
```

Ожидается: пост появился в канале; в ЛС админа нет алертов об ошибках.

- [ ] **Step 5: Проверить premium emoji**

Если в логах есть `send failed with premium emoji; disabling them` — ограничение Fragment подтвердилось. Тогда выставить `PREMIUM_EMOJI=off` в `.env`, чтобы не тратить лишнюю попытку отправки на каждом посте.

- [ ] **Step 6: Проверить идемпотентность на живой БД**

```bash
docker compose run --rm -e PUBLISH_NOW=1 bot
```

Ожидается: второго поста в канале нет, в логах `daily post already handled`.

- [ ] **Step 7: Запустить в фоне**

```bash
docker compose up -d bot
docker compose logs -f bot
```

- [ ] **Step 8: Коммит**

```bash
git add cmd/bot/main.go
git commit -m "feat: PUBLISH_NOW flag for manual publishing runs"
```

---

## Что остаётся за рамками Фазы 1

Реализуется отдельными планами после того, как канал заработает:

- Посты в 14:00 и 20:00, NASA APOD, Kp-индекс NOAA, карта Таро.
- Натальная карта, дома Placidus для пользователей, транзиты, синастрия.
- FSM сбора данных рождения, геокодинг Nominatim, таймзоны через `tzf`.
- Товары, Telegram Stars, очередь заказов, PDF, подписка на личный гороскоп.
- Возвраты, баны, рефералы.
- Админ-команды и полная статистика.
