# Фаза 5: подписка на ежедневный личный гороскоп — план реализации

**Goal:** Товар `sub_daily` (250 ⭐) включает подписку на 30 дней: каждое утро в 09:00 подписчик получает в ЛС личный прогноз по своей карте — транзиты на сегодня, а не общий текст канала.

**Architecture:** Подписка живёт в БД (`subscriptions`), очередь исполнения при оплате её активирует. Рассылка — отдельная джоба по расписанию, с тем же идемпотентным ключом в `jobs`, что и посты канала: рестарт не рассылает второй раз. Тексты — тот же `content.Analysis`, факты — транзиты на сутки.

Спека: §7 (`sub_daily`), §9 (`subscriptions`).

## Файловая структура

| Файл | Ответственность |
|---|---|
| `internal/store/migrations/0004_subscriptions.sql` | таблица subscriptions |
| `internal/store/subscriptions.go` | репозиторий подписок |
| `internal/orders/subscription.go` | активация и утренняя рассылка |
| `internal/orders/requests.go` | запрос личного дневного прогноза |

---

### Task 1: store — подписки

**Files:** Create `internal/store/migrations/0004_subscriptions.sql`, `internal/store/subscriptions.go`, `internal/store/subscriptions_test.go`

- `Subscribe(ctx, userID, chartID int64, until time.Time) (int64, error)` — продление активной подписки складывает срок, а не создаёт вторую.
- `ActiveSubscriptions(ctx, at time.Time) ([]Subscription, error)` — с tg_id владельца.
- `DeactivateExpired(ctx, at time.Time) (int, error)`.
- `DeactivateUserSubscriptions(ctx, userID int64) error` — понадобится возвратам (фаза 6).

- [x] Step 1: падающие тесты (активация, продление, выборка активных, истечение).
- [x] Step 2: миграция и репозиторий. [x] Step 3: PASS, коммит.

### Task 2: orders — активация подписки очередью

**Files:** Modify `internal/orders/worker.go`, `internal/orders/catalog.go`; Create `internal/orders/subscription.go`

- `Product.Deliverable()` уходит: очередь теперь умеет все товары каталога.
- Оплата `sub_daily` → `Subscribe(userID, chartID, now+30d)` → приветственное сообщение с датой окончания.

- [x] Step 1: падающие тесты воркера. [x] Step 2: реализация. [x] Step 3: PASS, коммит.

### Task 3: orders — утренняя рассылка

**Files:** `internal/orders/subscription.go`, `internal/orders/subscription_test.go`, `internal/orders/requests.go`

- `func (s *Subscriber) SendDaily(ctx context.Context, date time.Time) error` — джоба с ключом `sub_daily:<дата>`.
- Для каждой активной подписки: карта → транзиты на сутки → `content.Analysis` (фолбэк при отказе модели) → сообщение в ЛС.
- Сбой у одного подписчика не останавливает остальных; ошибки уходят админу.
- Истёкшие подписки деактивируются перед рассылкой.

- [x] Step 1: падающие тесты (двое подписчиков, ошибка у одного, идемпотентность по ключу).
- [x] Step 2: реализация. [x] Step 3: PASS, коммит.

### Task 4: wiring

**Files:** Modify `cmd/bot/main.go`, `internal/config/config.go`, `.env.example`

- `SUB_DAILY_TIME` (по умолчанию `09:00`) — время утренней рассылки в расписании.
- [x] Step 1: `go vet ./...`, `go test ./...` PASS. [x] Step 2: коммит.
