package config

import (
	"testing"
	"time"
)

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
	if len(c.OpenRouterAPIKeys) != 1 || c.OpenRouterAPIKeys[0] != "k" {
		t.Fatalf("keys = %#v, want the single key", c.OpenRouterAPIKeys)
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
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@c")
	t.Setenv("OPENROUTER_API_KEY", "sk-one, sk-two ,")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("DATABASE_URL", "postgres://x")

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.OpenRouterAPIKeys) != 2 || c.OpenRouterAPIKeys[1] != "sk-two" {
		t.Fatalf("keys = %#v, want two trimmed entries", c.OpenRouterAPIKeys)
	}
}

func TestLoadRequiresAtLeastOneAPIKey(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "t")
	t.Setenv("TELEGRAM_CHANNEL", "@c")
	t.Setenv("OPENROUTER_API_KEY", " , ")
	t.Setenv("OPENROUTER_MODELS", "m")
	t.Setenv("DATABASE_URL", "postgres://x")

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when no key is left after trimming")
	}
}
