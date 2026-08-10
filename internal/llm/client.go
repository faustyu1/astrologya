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
	"sync"
	"time"
)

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
	provider Provider
	keys     []string
	models   []string
	http     *http.Client
	baseURL  string

	mu sync.Mutex
	// key — с какого ключа начинать перебор: последний, который сработал.
	// Без этого каждая модель заново тратит вызов на ключ, у которого уже
	// кончилась суточная квота.
	key int
}

func NewClient(provider Provider, apiKeys []string, models []string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}
	if len(apiKeys) == 0 {
		apiKeys = []string{""}
	}
	return &Client{
		provider: provider,
		keys:     apiKeys,
		models:   models,
		http:     httpClient,
		baseURL:  provider.BaseURL(),
	}
}

// keyOrder возвращает порядок ключей, начиная с последнего сработавшего.
func (c *Client) keyOrder() []int {
	c.mu.Lock()
	start := c.key
	c.mu.Unlock()

	order := make([]int, 0, len(c.keys))
	for i := range c.keys {
		order = append(order, (start+i)%len(c.keys))
	}
	return order
}

// useKey запоминает ключ, на котором получился ответ.
func (c *Client) useKey(i int) {
	c.mu.Lock()
	c.key = i
	c.mu.Unlock()
}

// SetBaseURL переопределяет адрес провайдера. Нужен только тестам.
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
		for _, k := range c.keyOrder() {
			content, retryKey, err := c.tryModel(ctx, model, k, r, &errs)
			if err == nil {
				c.useKey(k)
				return Response{Content: content, Model: model}, nil
			}
			// Отказ не из-за ключа — другой ключ его не вылечит.
			if !retryKey {
				break
			}
		}
	}
	return Response{}, fmt.Errorf("llm: every model failed: %w", errors.Join(errs...))
}

// tryModel отрабатывает одну пару «модель и ключ». retryKey говорит, стоит ли
// повторить ту же модель с другим ключом: у бесплатных моделей суточный лимит
// считается на ключ, поэтому «модель недоступна» часто означает «этот ключ
// своё выбрал».
func (c *Client) tryModel(ctx context.Context, model string, key int,
	r Request, errs *[]error,
) (json.RawMessage, bool, error) {
	user := r.User

	for attempt := 1; attempt <= attemptsPerModel; attempt++ {
		content, err := c.call(ctx, c.keys[key], model, r.System, user)

		// Ответ без JSON — не отказ модели, а промах мимо формата: она
		// рассуждает вслух или отвечает прозой. Это лечится так же, как
		// невалидный формат, — повтором с указанием на ошибку.
		if errors.Is(err, errNoJSON) && attempt < attemptsPerModel {
			slog.Warn("llm output has no json",
				"provider", c.provider, "model", model, "key", key+1, "attempt", attempt)
			*errs = append(*errs, fmt.Errorf("%s key %d attempt %d: %w",
				model, key+1, attempt, err))
			user = r.User + "\n\nПредыдущий ответ пришёл без JSON. " +
				"Верни только JSON нужной формы — без markdown, пояснений и рассуждений."
			continue
		}

		if err != nil {
			// Отказ транспорта или мусор вместо JSON после всех попыток.
			// Повторять на той же модели с тем же ключом смысла нет: 429 за
			// миллисекунду не рассосётся, а квота тратится.
			retryKey := keyExhausted(err) && len(c.keys) > 1
			slog.Warn("llm model failed",
				"provider", c.provider, "model", model, "key", key+1,
				"next_key", retryKey, "err", err)
			*errs = append(*errs, fmt.Errorf("%s key %d: %w", model, key+1, err))
			return nil, retryKey, err
		}

		if r.Validate == nil {
			return content, false, nil
		}
		verr := r.Validate(content)
		if verr == nil {
			return content, false, nil
		}

		// Формат не сошёлся. Показываем модели, что именно не так:
		// со второй попытки бесплатные модели обычно исправляются.
		slog.Warn("llm output rejected",
			"model", model, "attempt", attempt, "err", verr)
		*errs = append(*errs, fmt.Errorf("%s attempt %d: invalid output: %w", model, attempt, verr))
		user = fmt.Sprintf(
			"%s\n\nПредыдущий ответ отклонён: %v\nИсправь и верни только JSON нужной формы.",
			r.User, verr)
	}
	// Модель отвечает, но не тем, чего мы просим. Ключ тут ни при чём.
	return nil, false, errors.New("invalid output")
}

// apiError — ответ провайдера с кодом состояния: по коду видно, виноват ключ
// или сама модель.
type apiError struct {
	status int
	body   string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("status %d: %s", e.status, e.body)
}

// keyExhausted — отказ, который лечится другим ключом: ключ не принят, на нём
// кончились деньги или он упёрся в лимит запросов. Отсутствующая модель (404)
// и сбой провайдера (5xx) сюда не попадают: там перебор ключей только сожжёт
// суточную квоту остальных.
func keyExhausted(err error) bool {
	var e *apiError
	if !errors.As(err, &e) {
		return false
	}
	switch e.status {
	case http.StatusUnauthorized, http.StatusPaymentRequired,
		http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	return false
}

func (c *Client) call(ctx context.Context, apiKey, model, system, user string) (json.RawMessage, error) {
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
	req.Header.Set("Authorization", "Bearer "+apiKey)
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
		return nil, &apiError{status: resp.StatusCode, body: truncate(string(body), 200)}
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
