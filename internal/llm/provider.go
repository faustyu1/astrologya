package llm

import (
	"fmt"
	"strings"
)

// Provider — чей API дёргаем. Google AI Studio отдаёт OpenAI-совместимый
// эндпоинт, поэтому от OpenRouter он отличается только адресом и именами
// моделей: тело запроса, ответ и коды ошибок те же, и один клиент работает
// с обоими.
type Provider string

const (
	OpenRouter Provider = "openrouter"
	Google     Provider = "google"
)

// BaseURL — адрес chat-completions выбранного провайдера.
func (p Provider) BaseURL() string {
	switch p {
	case Google:
		return "https://generativelanguage.googleapis.com/v1beta/openai"
	default:
		return "https://openrouter.ai/api/v1"
	}
}

// ParseProvider читает значение переключателя. Пустая строка — OpenRouter:
// на нём бот жил до появления второго провайдера, и старый .env должен
// продолжать работать без правок.
func ParseProvider(s string) (Provider, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", string(OpenRouter):
		return OpenRouter, nil
	case string(Google), "gemini", "aistudio", "google-ai-studio":
		return Google, nil
	}
	return "", fmt.Errorf("unknown provider %q (want %q or %q)", s, OpenRouter, Google)
}
