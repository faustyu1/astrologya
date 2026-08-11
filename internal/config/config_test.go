package config

import (
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/llm"
)

func TestLoadRequiresToken(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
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
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@astrologyanescam")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("OPENROUTER_MODELS", "a/b:free, c/d:free")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("ADMIN_TELEGRAM_ID", "1415937101")
	// Проверяем именно дефолт, поэтому гасим значение из .env контейнера.
	t.Setenv("OPENROUTER_DAILY_LIMIT", "")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.LLMModels) != 2 || c.LLMModels[1] != "c/d:free" {
		t.Fatalf("models = %#v, want two trimmed entries", c.LLMModels)
	}
	if len(c.LLMAPIKeys) != 1 || c.LLMAPIKeys[0] != "k" {
		t.Fatalf("keys = %#v, want the single key", c.LLMAPIKeys)
	}
	if c.OpenRouterDailyLimit != 1000 {
		t.Fatalf("daily limit = %d, want default 1000", c.OpenRouterDailyLimit)
	}
	if c.AdminTelegramID != 1415937101 {
		t.Fatalf("admin id = %d", c.AdminTelegramID)
	}
}

func TestLoadTimeoutDefaultAndOverride(t *testing.T) {
	setRequired := func(t *testing.T) {
		t.Setenv("LLM_PROVIDER", "")
		t.Setenv("TELEGRAM_BOT_TOKEN", "t")
		t.Setenv("TELEGRAM_CHANNEL", "@c")
		t.Setenv("OPENROUTER_API_KEY", "k")
		t.Setenv("OPENROUTER_MODELS", "m")
		t.Setenv("DATABASE_URL", "postgres://x")
	}

	t.Run("default", func(t *testing.T) {
		setRequired(t)
		c, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.LLMTimeout != 5*time.Minute {
			t.Errorf("timeout = %v, want 5m", c.LLMTimeout)
		}
	})

	t.Run("override", func(t *testing.T) {
		setRequired(t)
		t.Setenv("LLM_TIMEOUT", "90s")
		c, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if c.LLMTimeout != 90*time.Second {
			t.Errorf("timeout = %v, want 90s", c.LLMTimeout)
		}
	})

	t.Run("garbage is rejected", func(t *testing.T) {
		setRequired(t)
		t.Setenv("LLM_TIMEOUT", "быстро")
		if _, err := Load(); err == nil {
			t.Fatal("expected an error for an unparsable duration")
		}
	})
}

func TestLoadSkyAndEveningDefaults(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@c")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("NASA_API_KEY", "")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.PostTimeSky != "14:00" {
		t.Errorf("sky time = %q, want default 14:00", c.PostTimeSky)
	}
	if c.PostTimeEvening != "20:00" {
		t.Errorf("evening time = %q, want default 20:00", c.PostTimeEvening)
	}
	if c.NASAAPIKey != "" {
		t.Errorf("NASA key = %q, want empty by default", c.NASAAPIKey)
	}
}

func TestLoadSkyAndEveningOverride(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@c")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("POST_TIME_SKY", "13:30")
	t.Setenv("POST_TIME_EVENING", "21:15")
	t.Setenv("NASA_API_KEY", "nasa-key")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.PostTimeSky != "13:30" {
		t.Errorf("sky time = %q, want 13:30", c.PostTimeSky)
	}
	if c.PostTimeEvening != "21:15" {
		t.Errorf("evening time = %q, want 21:15", c.PostTimeEvening)
	}
	if c.NASAAPIKey != "nasa-key" {
		t.Errorf("NASA key = %q, want nasa-key", c.NASAAPIKey)
	}
}

// Ключей может быть несколько через запятую: у бесплатных моделей суточный
// лимит считается на ключ.
func TestLoadParsesSeveralAPIKeys(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@c")
	t.Setenv("OPENROUTER_API_KEY", "sk-one, sk-two ,")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("DATABASE_URL", "postgres://x")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.LLMAPIKeys) != 2 || c.LLMAPIKeys[1] != "sk-two" {
		t.Fatalf("keys = %#v, want two trimmed entries", c.LLMAPIKeys)
	}
}

// Провайдер по умолчанию — OpenRouter: старый .env без LLM_PROVIDER должен
// работать как работал.
func TestLoadDefaultsToOpenRouter(t *testing.T) {
	setBase(t)
	t.Setenv("OPENROUTER_API_KEY", "or-key")
	t.Setenv("OPENROUTER_MODELS", "a/b:free")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.LLMProvider != llm.OpenRouter {
		t.Fatalf("provider = %q, want openrouter", c.LLMProvider)
	}
	if len(c.LLMAPIKeys) != 1 || c.LLMAPIKeys[0] != "or-key" {
		t.Fatalf("keys = %#v, want the OpenRouter key", c.LLMAPIKeys)
	}
}

// С LLM_PROVIDER=google берутся ключи и модели Google, а ключи OpenRouter
// игнорируются — иначе переключатель ничего не переключает.
func TestLoadSwitchesToGoogle(t *testing.T) {
	setBase(t)
	t.Setenv("OPENROUTER_API_KEY", "or-key")
	t.Setenv("OPENROUTER_MODELS", "a/b:free")
	t.Setenv("LLM_PROVIDER", "google")
	t.Setenv("GOOGLE_API_KEYS", `"g-one","g-two"`)
	t.Setenv("GOOGLE_MODELS", "gemini-2.5-flash, gemini-2.0-flash")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.LLMProvider != llm.Google {
		t.Fatalf("provider = %q, want google", c.LLMProvider)
	}
	// Кавычки, если они всё же дошли до процесса, в ключ попасть не должны.
	if len(c.LLMAPIKeys) != 2 || c.LLMAPIKeys[0] != "g-one" || c.LLMAPIKeys[1] != "g-two" {
		t.Fatalf("keys = %#v, want two unquoted Google keys", c.LLMAPIKeys)
	}
	if len(c.LLMModels) != 2 || c.LLMModels[1] != "gemini-2.0-flash" {
		t.Fatalf("models = %#v, want two Google models", c.LLMModels)
	}
}

// Ключи OpenRouter не заменяют пустой GOOGLE_API_KEYS: молча уйти к другому
// провайдеру хуже, чем не подняться.
func TestLoadRequiresKeysOfSelectedProvider(t *testing.T) {
	setBase(t)
	t.Setenv("OPENROUTER_API_KEY", "or-key")
	t.Setenv("OPENROUTER_MODELS", "a/b:free")
	t.Setenv("LLM_PROVIDER", "google")
	t.Setenv("GOOGLE_API_KEYS", "")
	t.Setenv("GOOGLE_MODELS", "gemini-2.5-flash")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when GOOGLE_API_KEYS is empty")
	}
}

func TestLoadRejectsUnknownProvider(t *testing.T) {
	setBase(t)
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("LLM_PROVIDER", "openai")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error for an unknown provider")
	}
}

// setBase выставляет всё обязательное, кроме настроек модели: их каждый тест
// задаёт сам.
func setBase(t *testing.T) {
	t.Helper()
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@c")
	t.Setenv("DATABASE_URL", "postgres://x")
}

func TestLoadRequiresAtLeastOneAPIKey(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@c")
	t.Setenv("OPENROUTER_API_KEY", " , ")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("DATABASE_URL", "postgres://x")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when no key is left after trimming")
	}
}
