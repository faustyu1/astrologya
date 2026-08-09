# Фаза 7: админка и алерты — план реализации

**Goal:** Владелец видит состояние бота и управляет им из ЛС: статистика, здоровье джоб и очереди, перегенерация постов, превью, баны, рассылка. Проблемы приходят сами — алертом.

**Architecture:** Новый пакет `internal/admin` — разбор команд и форматирование ответов; данные берёт из `store`, посты трогает через `bot.Publisher`. Доступ строго по `ADMIN_TELEGRAM_ID`. `bot.Handler` только маршрутизирует апдейт админу.

Спека: §11 (админка), §12 (обработка отказов).

## Файловая структура

| Файл | Ответственность |
|---|---|
| `internal/store/admin.go` | сводная статистика, здоровье джоб, список пользователей |
| `internal/bot/publisher.go` | сборка поста без публикации (`Preview`) и перевыпуск (`Regen`) |
| `internal/admin/admin.go` | команды `/stats`, `/health`, `/regen`, `/preview`, `/ban`, `/unban`, `/broadcast` |
| `internal/llm/limiter.go` | алерт при 80% суточной квоты |

---

### Task 1: store — данные для админки

**Files:** Create `internal/store/admin.go`, `internal/store/admin_test.go`

- `Stats(ctx, day time.Time) (Stats, error)` — пользователи, заказы по статусам, звёзды, активные подписки, расход LLM за сутки.
- `RecentJobs(ctx, limit int) ([]Job, error)` — статус, попытки, последняя ошибка.
- `ResetJob(ctx, key string) error` — снять отметку выполнения, чтобы пост можно было выпустить заново.
- `AllTelegramIDs(ctx) ([]int64, error)` — для рассылки, без забаненных.

- [ ] Step 1: падающие тесты. [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 2: publisher — превью и перевыпуск

**Files:** Modify `internal/bot/publisher.go`, тесты рядом

- Сборка текста выносится из `publishX` в `buildX`: один и тот же путь для публикации и для превью.
- `Preview(ctx, kind string, day time.Time) (string, error)` — ничего не отправляет.
- `Regen(ctx, kind string, day time.Time) error` — сбрасывает джобу и публикует заново.

- [ ] Step 1: падающие тесты. [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 3: admin — команды

**Files:** Create `internal/admin/admin.go`, `internal/admin/admin_test.go`; Modify `internal/bot/handlers.go`

- Чужой Telegram ID не видит ни одной админской команды.
- `/stats`, `/health`, `/regen <kind> [дата]`, `/preview <kind>`, `/ban <id>`, `/unban <id>`, `/broadcast <текст>`.
- Рассылка идёт с паузой между сообщениями и сообщает итог: доставлено/не доставлено.

- [ ] Step 1: падающие тесты. [ ] Step 2: реализация. [ ] Step 3: PASS, коммит.

### Task 4: алерты и wiring

**Files:** Modify `internal/llm/limiter.go`, `cmd/bot/main.go`

- Пересечение 80% суточной квоты — один алерт в сутки, а не на каждый вызов.
- [ ] Step 1: `go vet ./...`, `go test ./...` PASS. [ ] Step 2: коммит.
