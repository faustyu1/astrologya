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

type Request struct {
	System   string
	User     string
	CacheKey string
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
		httpClient = &http.Client{Timeout: 120 * time.Second}
	}
	return &Client{apiKey: apiKey, models: models, http: httpClient, baseURL: defaultBaseURL}
}

// SetBaseURL переопределяет адрес API. Нужен только тестам.
func (c *Client) SetBaseURL(u string) { c.baseURL = u }

// Complete проходит по цепочке моделей и возвращает первый валидный ответ.
// Бесплатные модели часто отдают 429 или мусор вместо JSON, поэтому
// фолбэк на следующую модель — штатный путь, а не аварийный.
func (c *Client) Complete(ctx context.Context, r Request) (Response, error) {
	var errs []error

	for _, model := range c.models {
		content, err := c.call(ctx, model, r)
		if err != nil {
			slog.Warn("llm model failed", "model", model, "err", err)
			errs = append(errs, fmt.Errorf("%s: %w", model, err))
			continue
		}
		return Response{Content: content, Model: model}, nil
	}
	return Response{}, fmt.Errorf("llm: every model failed: %w", errors.Join(errs...))
}

func (c *Client) call(ctx context.Context, model string, r Request) (json.RawMessage, error) {
	payload, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": r.System},
			{"role": "user", "content": r.User},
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
