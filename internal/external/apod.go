package external

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const apodBaseURL = "https://api.nasa.gov/planetary/apod"

// APOD — Astronomy Picture of the Day. media_type бывает image и video:
// постим только картинку, поэтому video не отбрасываем на уровне парсера —
// решение о вложении принимает вызывающий код.
type APOD struct {
	Date        string `json:"date"`
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	URL         string `json:"url"`
	MediaType   string `json:"media_type"`
}

type APODClient struct {
	apiKey  string
	http    *http.Client
	baseURL string
}

func NewAPODClient(apiKey string, httpClient *http.Client) *APODClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &APODClient{apiKey: apiKey, http: httpClient, baseURL: apodBaseURL}
}

// SetBaseURL переопределяет адрес API. Нужен только тестам.
func (c *APODClient) SetBaseURL(u string) { c.baseURL = u }

// ForDate возвращает APOD за указанную дату.
func (c *APODClient) ForDate(ctx context.Context, date time.Time) (*APOD, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("apod: build request: %w", err)
	}
	q := req.URL.Query()
	q.Set("api_key", c.apiKey)
	q.Set("date", date.UTC().Format("2006-01-02"))
	req.URL.RawQuery = q.Encode()

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apod: do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("apod: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apod: status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	var apod APOD
	if err := json.Unmarshal(body, &apod); err != nil {
		return nil, fmt.Errorf("apod: decode: %w", err)
	}
	if apod.URL == "" {
		return nil, fmt.Errorf("apod: empty url in response")
	}
	return &apod, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
