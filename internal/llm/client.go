package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

const defaultBaseURL = "https://openrouter.ai/api/v1"

// DefaultTimeout рассчитан на медленные бесплатные модели: крупные из них
// отдают ответ на двенадцать знаков минутами. Пост генерируется заранее по
// расписанию, поэтому долгое ожидание здесь никому не мешает.
const DefaultTimeout = 5 * time.Minute

type Request struct {
	System   string
	User     string
	CacheKey string

	// Validate проверяет ответ модели по смыслу, а не по синтаксису.
	// Синтаксически верный JSON с двенадцатью знаками вместо тринадцати —
	// это брак, который должен приводить к повтору и переходу на следующую
	// модель, а не всплывать наверх после того, как ответ уже принят.
	// nil означает «принимать любой валидный JSON».
	Validate func(json.RawMessage) error
}

type Response struct {
	Content json.RawMessage
	Model   string
	Cached  bool
}

type Client struct {
	apiKey  string
	models  []string
	http    *http.Client
	baseURL string
}

func NewClient(apiKey string, models []string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}
	return &Client{apiKey: apiKey, models: models, http: httpClient, baseURL: defaultBaseURL}
}

// SetBaseURL переопределяет адрес API. Нужен только тестам.
func (c *Client) SetBaseURL(u string) { c.baseURL = u }

// Complete проходит по цепочке моделей и возвращает первый валидный ответ.
// Бесплатные модели часто отдают 429 или мусор вместо JSON, поэтому
// фолбэк на следующую модель — штатный путь, а не аварийный.
// attemptsPerModel — бесплатные модели регулярно промахиваются мимо формата
// с первого раза, но со второй попытки, увидев текст ошибки, обычно
// исправляются. Больше двух попыток тратит суточную квоту впустую.
const attemptsPerModel = 2

func (c *Client) Complete(ctx context.Context, r Request) (Response, error) {
	var errs []error

	for _, model := range c.models {
		user := r.User

		for attempt := 1; attempt <= attemptsPerModel; attempt++ {
			content, err := c.call(ctx, model, r.System, user)
			if err != nil {
				// Отказ транспорта или мусор вместо JSON. Повторять на той
				// же модели смысла нет: 429 за миллисекунду не рассосётся,
				// а квота тратится. Сразу к следующей модели.
				slog.Warn("llm model failed", "model", model, "err", err)
				errs = append(errs, fmt.Errorf("%s: %w", model, err))
				break
			}

			if r.Validate == nil {
				return Response{Content: content, Model: model}, nil
			}
			verr := r.Validate(content)
			if verr == nil {
				return Response{Content: content, Model: model}, nil
			}

			// Формат не сошёлся. Показываем модели, что именно не так:
			// со второй попытки бесплатные модели обычно исправляются.
			slog.Warn("llm output rejected",
				"model", model, "attempt", attempt, "err", verr)
			errs = append(errs, fmt.Errorf("%s attempt %d: invalid output: %w", model, attempt, verr))
			user = fmt.Sprintf(
				"%s\n\nПредыдущий ответ отклонён: %v\nИсправь и верни только JSON нужной формы.",
				r.User, verr)
		}
	}
	return Response{}, fmt.Errorf("llm: every model failed: %w", errors.Join(errs...))
}

func (c *Client) call(ctx context.Context, model, system, user string) (json.RawMessage, error) {
	payload, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode envelope: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, errors.New("no choices in response")
	}
	return ExtractJSON(parsed.Choices[0].Message.Content)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Completer позволяет подменить клиент в тестах и обернуть его лимитером.
type Completer interface {
	Complete(ctx context.Context, r Request) (Response, error)
}

var _ Completer = (*Client)(nil)
