package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/faustyu/astrologya/internal/llm"
)

type Config struct {
	TelegramBotToken     string
	TelegramChannel      string
	TelegramBotUsername  string
	AdminTelegramID      int64
	DatabaseURL          string
	LLMProvider          llm.Provider
	LLMAPIKeys           []string
	LLMModels            []string
	OpenRouterDailyLimit int
	LLMTimeout           time.Duration
	PremiumEmoji         bool
	SwePhePath           string
	PostTimeDaily        string
	PostTimeSky          string
	PostTimeEvening      string
	SubDailyTime         string
	NASAAPIKey           string
	OrderWorkerInterval  time.Duration
}

// LLMSettings читает переключатель провайдера и его ключи с моделями.
// Вынесено из Load, потому что режим preview конфиг не загружает — базы и
// Telegram у него нет, — но модель дёргает тем же клиентом.
//
// Ключей у обоих провайдеров может быть несколько через запятую: суточный
// лимит бесплатных моделей считается на ключ, и следующий подхватывает
// работу, когда предыдущий своё выбрал.
func LLMSettings() (llm.Provider, []string, []string, error) {
	provider, err := llm.ParseProvider(os.Getenv("LLM_PROVIDER"))
	if err != nil {
		return "", nil, nil, fmt.Errorf("config: LLM_PROVIDER: %w", err)
	}

	keysVar, modelsVar := llmVars(provider)
	return provider, list(os.Getenv(keysVar)), list(os.Getenv(modelsVar)), nil
}

// llmVars — имена переменных выбранного провайдера. Нужны и для чтения, и для
// сообщения об ошибке, чтобы владелец видел, что именно не заполнено.
func llmVars(p llm.Provider) (keys, models string) {
	if p == llm.Google {
		return "GOOGLE_API_KEYS", "GOOGLE_MODELS"
	}
	return "OPENROUTER_API_KEY", "OPENROUTER_MODELS"
}

func Load() (Config, error) {
	c := Config{
		TelegramBotToken:    os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramChannel:     os.Getenv("TELEGRAM_CHANNEL"),
		TelegramBotUsername: os.Getenv("TELEGRAM_BOT_USERNAME"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		PremiumEmoji:        envOr("PREMIUM_EMOJI", "on") == "on",
		SwePhePath:          envOr("SWE_EPHE_PATH", "/ephe"),
		PostTimeDaily:       envOr("POST_TIME_DAILY", "08:00"),
		PostTimeSky:         envOr("POST_TIME_SKY", "14:00"),
		PostTimeEvening:     envOr("POST_TIME_EVENING", "20:00"),
		SubDailyTime:        envOr("SUB_DAILY_TIME", "09:00"),
		NASAAPIKey:          os.Getenv("NASA_API_KEY"),
	}

	provider, keys, models, err := LLMSettings()
	if err != nil {
		return Config{}, err
	}
	c.LLMProvider, c.LLMAPIKeys, c.LLMModels = provider, keys, models

	limit, err := strconv.Atoi(envOr("OPENROUTER_DAILY_LIMIT", "1000"))
	if err != nil {
		return Config{}, fmt.Errorf("config: OPENROUTER_DAILY_LIMIT: %w", err)
	}
	c.OpenRouterDailyLimit = limit

	timeout, err := time.ParseDuration(envOr("LLM_TIMEOUT", llm.DefaultTimeout.String()))
	if err != nil {
		return Config{}, fmt.Errorf("config: LLM_TIMEOUT: %w", err)
	}
	c.LLMTimeout = timeout

	// Очередь разборов опрашивается часто: человек уже заплатил и ждёт.
	interval, err := time.ParseDuration(envOr("ORDER_WORKER_INTERVAL", "30s"))
	if err != nil {
		return Config{}, fmt.Errorf("config: ORDER_WORKER_INTERVAL: %w", err)
	}
	c.OrderWorkerInterval = interval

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
	} {
		if req.val == "" {
			return Config{}, fmt.Errorf("config: %s is required", req.name)
		}
	}
	// Спрашиваем ключи и модели только у выбранного провайдера: держать
	// заполненными оба набора ради переключателя никто не обязан.
	keysVar, modelsVar := llmVars(c.LLMProvider)
	if len(c.LLMAPIKeys) == 0 {
		return Config{}, fmt.Errorf("config: %s is required for LLM_PROVIDER=%s", keysVar, c.LLMProvider)
	}
	if len(c.LLMModels) == 0 {
		return Config{}, fmt.Errorf("config: %s is required for LLM_PROVIDER=%s", modelsVar, c.LLMProvider)
	}
	return c, nil
}

// list разбирает список через запятую, отбрасывая пустое, пробелы и кавычки
// вокруг элементов. Кавычки снимаются на случай, когда переменная приходит
// не из .env, а экспортом: в самом .env писать KEY="a","b" нельзя — docker
// compose разбирает файл сам и на такой записи падает целиком.
func list(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
