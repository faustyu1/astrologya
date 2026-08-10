# Деплой на сервер

Бот ездит одним docker-compose стеком: `postgres` + `bot`. Миграции
применяются самим ботом при старте (`store.Migrate` в `cmd/bot/main.go`),
поэтому отдельного шага для схемы нет.

Требования к серверу: Docker с плагином `compose`, ~2 ГБ RAM и ~3 ГБ диска
(сборка тянет исходники Swiss Ephemeris и компилирует cgo-часть).

## 1. Docker на сервере

```bash
curl -fsSL https://get.docker.com | sh
```

## 2. Доступ к приватной репе

Репозиторий приватный, поэтому серверу нужен собственный ключ. На сервере:

```bash
ssh-keygen -t ed25519 -C astrologya-server -f ~/.ssh/id_ed25519 -N ""
```

Публичную часть (`cat ~/.ssh/id_ed25519.pub`) добавь в GitHub как **Deploy
key** репозитория: Settings → Deploy keys → Add deploy key. Галку «Allow
write access» не ставь — серверу нужно только читать.

## 3. Клон и конфиг

```bash
git clone git@github.com:faustyu1/astrologya.git ~/astrologya
```

```bash
cd ~/astrologya && cp .env.example .env
```

Заполни в `.env`:

| Переменная | Что класть |
|---|---|
| `TELEGRAM_BOT_TOKEN` | токен от @BotFather |
| `TELEGRAM_BOT_USERNAME` | юзернейм бота без `@` — из него строятся диплинки |
| `TELEGRAM_CHANNEL` | канал для постов, `@astrologyanescam` |
| `ADMIN_TELEGRAM_ID` | твой Telegram ID — под ним работают админ-команды |
| `LLM_PROVIDER` | `openrouter` (по умолчанию) или `google` — чей API дёргать |
| `OPENROUTER_API_KEY` | ключ OpenRouter; можно несколько через запятую — исчерпанный ключ уступает следующему |
| `OPENROUTER_MODELS` | список моделей через запятую, в порядке фолбэка |
| `GOOGLE_API_KEYS` | ключи Google AI Studio через запятую, без кавычек вокруг каждого (нужны при `LLM_PROVIDER=google`) |
| `GOOGLE_MODELS` | модели Google через запятую, например `gemini-2.5-flash,gemini-2.0-flash` |
| `NASA_API_KEY` | ключ APOD (можно `DEMO_KEY`, но лимиты низкие) |
| `POSTGRES_PASSWORD` | свой пароль: `openssl rand -hex 24` |

`.env` в git не попадает и попасть не должен — он в `.gitignore`.

Провайдер переключается одной строкой в `.env` и перезапуском бота
(`docker compose up -d bot`): пересборка не нужна, оба API говорят на одном
диалекте. Заполнять оба набора ключей не обязательно — берётся только тот,
что выбран в `LLM_PROVIDER`; чей API отвечает, видно в логе строкой
`llm provider selected`.

## 4. Запуск

```bash
docker compose up -d --build postgres bot
```

Первая сборка занимает 5–10 минут: собирается `libswe.a`. Дальше образ
кэшируется.

Проверить, что поднялось:

```bash
docker compose ps && docker compose logs -f bot
```

## 5. Обновление

```bash
cd ~/astrologya && git pull && docker compose up -d --build bot
```

Postgres при этом не трогается, данные лежат в томе `pgdata`.

## 6. Бэкап базы

```bash
docker compose exec -T postgres pg_dump -U astro astro | gzip > ~/astro-$(date +%F).sql.gz
```

Восстановление:

```bash
gunzip -c ~/astro-2026-08-10.sql.gz | docker compose exec -T postgres psql -U astro astro
```

## Что важно не сломать

- **Порт Postgres.** В `docker-compose.yml` он привязан к `127.0.0.1:5433`.
  Если убрать префикс адреса, база окажется открыта в интернет.
- **Сервис `dev`.** Он монтирует исходники и ходит в базу `astro_test` —
  нужен только для тестов, на сервере не поднимай. Отсюда явный список
  сервисов в командах выше вместо голого `docker compose up -d`.
- **Часовой пояс.** Расписание постов (`POST_TIME_*`, `SUB_DAILY_TIME`)
  считается в `TZ` из `.env`, а не в таймзоне сервера.
