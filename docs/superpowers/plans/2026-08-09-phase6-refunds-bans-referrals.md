# Фаза 6: возвраты, баны, рефералы — план реализации

**Goal:** Возврат звёзд закрывает пользователю доступ, рефералы приводят новых людей и вознаграждаются бесплатной натальной картой.

**Architecture:** Вся денежная и «доступная» логика живёт в БД одной транзакцией: возврат помечает платёж, банит пользователя и гасит подписку разом. Реферальная связь — отдельная таблица с уникальным приглашённым, награда выдаётся кредитом `free_natal_credits`, который тратится при заказе натальной карты. `bot` только маршрутизирует апдейты.

Спека: §7.2 (возвраты), §7.3 (рефералы), §9 (схема).

## Файловая структура

| Файл | Ответственность |
|---|---|
| `internal/store/migrations/0005_referrals.sql` | referrals, referred_by, free_natal_credits |
| `internal/store/accounts.go` | бан, разбан, возврат, рефералы, кредиты |
| `internal/bot/handlers.go` | проверка бана, `refunded_payment`, диплинк `ref_` |
| `internal/bot/orders.go` | награда за реферала, трата бесплатной натальной карты |

---

### Task 1: store — возвраты, баны, рефералы

**Files:** Create `internal/store/migrations/0005_referrals.sql`, `internal/store/accounts.go`, `internal/store/accounts_test.go`

- `RefundPayment(ctx, chargeID string) (userID int64, err error)` — одной транзакцией: платёж `refunded`, `is_banned=true`, `ban_reason='refund'`, подписки выключены.
- `BanUser(ctx, tgID, reason)`, `UnbanUser(ctx, tgID)`, `IsBanned(ctx, tgID) (bool, error)`.
- `LinkReferral(ctx, inviterTgID, inviteeTgID int64) error` — самореферал и повторная привязка отклоняются.
- `RewardReferral(ctx, inviteeUserID int64) (inviterTgID int64, granted bool, err error)` — при первом заказе; каждые три приглашённых дают кредит.
- `UseFreeNatalCredit(ctx, userID int64) (bool, error)`.

- [ ] Step 1: падающие тесты. [ ] Step 2: миграция и репозиторий. [ ] Step 3: PASS, коммит.

### Task 2: bot — бан, возврат, приглашения

**Files:** Modify `internal/bot/handlers.go`, `internal/bot/orders.go`; тесты рядом

- Забаненному отвечаем отказом на всё, кроме `/start`.
- `refunded_payment` → `RefundPayment` → сообщение человеку и алерт админу.
- `/start ref_<id>` привязывает приглашённого; `/invite` выдаёт ссылку.
- Первый заказ приглашённого начисляет прогресс пригласившему, третий — бесплатную натальную карту.
- Заказ `natal` при наличии кредита уходит в очередь без счёта.

- [ ] Step 1: падающие тесты. [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 3: wiring

**Files:** Modify `cmd/bot/main.go`

- [ ] Step 1: `go vet ./...`, `go test ./...` PASS. [ ] Step 2: коммит.
