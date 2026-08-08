package external

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const nominatimBaseURL = "https://nominatim.openstreetmap.org"

// GeoPlace — найденное место.
type GeoPlace struct {
	DisplayName string
	Lat         float64
	Lon         float64
	Type        string // "city", "town", "village", "suburb", "neighbourhood"…
}

type NominatimClient struct {
	http      *http.Client
	baseURL   string
	userAgent string
}

// NewNominatimClient создаёт клиент Nominatim. userAgent обязателен: сервис
// требует его для обращения. Клиент без ключа, лимит 1 запрос/сек.
func NewNominatimClient(userAgent string, httpClient *http.Client) *NominatimClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &NominatimClient{http: httpClient, baseURL: nominatimBaseURL, userAgent: userAgent}
}

// SetBaseURL переопределяет адрес API. Нужен только тестам.
func (c *NominatimClient) SetBaseURL(u string) { c.baseURL = u }

// Search ищет места по свободному тексту. Результаты в порядке важности,
// которую возвращает Nominatim.
func (c *NominatimClient) Search(ctx context.Context, query string) ([]GeoPlace, error) {
	u, err := url.Parse(c.baseURL + "/search")
	if err != nil {
		return nil, fmt.Errorf("nominatim: build url: %w", err)
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("format", "json")
	q.Set("limit", "5")
	q.Set("accept-language", "ru")
	q.Set("addressdetails", "0")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("nominatim: build request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nominatim: do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("nominatim: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nominatim: status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	var raw []struct {
		DisplayName string `json:"display_name"`
		Lat         string `json:"lat"`
		Lon         string `json:"lon"`
		Type        string `json:"type"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("nominatim: decode: %w", err)
	}

	out := make([]GeoPlace, 0, len(raw))
	for _, r := range raw {
		lat, err := strconv.ParseFloat(r.Lat, 64)
		if err != nil {
			continue
		}
		lon, err := strconv.ParseFloat(r.Lon, 64)
		if err != nil {
			continue
		}
		out = append(out, GeoPlace{
			DisplayName: r.DisplayName,
			Lat:         lat,
			Lon:         lon,
			Type:        r.Type,
		})
	}
	return out, nil
}
