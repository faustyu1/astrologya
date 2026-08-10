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
	OpenRouterAPIKeys    []string
	OpenRouterModels     []string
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

	c.OpenRouterModels = list(os.Getenv("OPENROUTER_MODELS"))
	// Ключей может быть несколько через запятую: у бесплатных моделей
	// суточный лимит считается на ключ, и второй ключ продолжает работу,
	// когда первый своё выбрал.
	c.OpenRouterAPIKeys = list(os.Getenv("OPENROUTER_API_KEY"))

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
	if len(c.OpenRouterAPIKeys) == 0 {
		return Config{}, fmt.Errorf("config: OPENROUTER_API_KEY is required")
	}
	if len(c.OpenRouterModels) == 0 {
		return Config{}, fmt.Errorf("config: OPENROUTER_MODELS is required")
	}
	return c, nil
}

// list разбирает список через запятую, отбрасывая пустое и пробелы.
func list(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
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
