package external

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const kpBaseURL = "https://services.swpc.noaa.gov/products/noaa-planetary-k-index.json"

// KpReading — текущее значение планетарного Kp-индекса NOAA (0–9).
type KpReading struct {
	Time  time.Time
	Value float64
}

type KPClient struct {
	http    *http.Client
	baseURL string
}

func NewKPClient(httpClient *http.Client) *KPClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &KPClient{http: httpClient, baseURL: kpBaseURL}
}

// SetBaseURL переопределяет адрес API. Нужен только тестам.
func (c *KPClient) SetBaseURL(u string) { c.baseURL = u }

// Latest возвращает последнюю доступную строку Kp-индекса. Ответ NOAA — это
// JSON-массив строк: первая строка — заголовки, остальные — данные.
func (c *KPClient) Latest(ctx context.Context) (KpReading, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL, nil)
	if err != nil {
		return KpReading{}, fmt.Errorf("kp: build request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return KpReading{}, fmt.Errorf("kp: do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return KpReading{}, fmt.Errorf("kp: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return KpReading{}, fmt.Errorf("kp: status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	var rows [][]json.RawMessage
	if err := json.Unmarshal(body, &rows); err != nil {
		return KpReading{}, fmt.Errorf("kp: decode: %w", err)
	}
	if len(rows) < 2 {
		return KpReading{}, fmt.Errorf("kp: no data rows in response")
	}

	last := rows[len(rows)-1]
	if len(last) < 2 {
		return KpReading{}, fmt.Errorf("kp: row too short: %v", last)
	}

	var timeTag, valueRaw string
	if err := cellString(last[0], &timeTag); err != nil {
		return KpReading{}, fmt.Errorf("kp: parse time tag: %w", err)
	}
	if err := cellString(last[1], &valueRaw); err != nil {
		return KpReading{}, fmt.Errorf("kp: parse value cell: %w", err)
	}

	ts, err := time.Parse("2006-01-02 15:04:05", timeTag)
	if err != nil {
		return KpReading{}, fmt.Errorf("kp: parse time %q: %w", timeTag, err)
	}
	value, err := strconv.ParseFloat(valueRaw, 64)
	if err != nil {
		return KpReading{}, fmt.Errorf("kp: parse value %q: %w", valueRaw, err)
	}
	return KpReading{Time: ts, Value: value}, nil
}

// cellString читает JSON-ячейку как строку. NOAA иногда отдаёт числа без
// кавычек, поэтому на случай числа пробуем ещё один вариант.
func cellString(raw json.RawMessage, dst *string) error {
	if err := json.Unmarshal(raw, dst); err == nil {
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(raw, &num); err != nil {
		return err
	}
	*dst = num.String()
	return nil
}
