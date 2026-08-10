package llm

import "testing"

func TestParseProvider(t *testing.T) {
	for raw, want := range map[string]Provider{
		"":                 OpenRouter,
		"openrouter":       OpenRouter,
		" OpenRouter ":     OpenRouter,
		"google":           Google,
		"GOOGLE":           Google,
		"gemini":           Google,
		"google-ai-studio": Google,
	} {
		got, err := ParseProvider(raw)
		if err != nil {
			t.Fatalf("ParseProvider(%q): %v", raw, err)
		}
		if got != want {
			t.Errorf("ParseProvider(%q) = %q, want %q", raw, got, want)
		}
	}

	if _, err := ParseProvider("openai"); err == nil {
		t.Error("expected an error for an unknown provider")
	}
}

// Клиент должен стучаться в API выбранного провайдера, а не в зашитый по
// умолчанию OpenRouter.
func TestNewClientUsesProviderBaseURL(t *testing.T) {
	for _, p := range []Provider{OpenRouter, Google} {
		c := NewClient(p, []string{"key"}, []string{"model"}, nil)
		if c.baseURL != p.BaseURL() {
			t.Errorf("%s: baseURL = %q, want %q", p, c.baseURL, p.BaseURL())
		}
	}
	if OpenRouter.BaseURL() == Google.BaseURL() {
		t.Error("providers must not share a base URL")
	}
}
