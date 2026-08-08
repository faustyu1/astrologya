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
