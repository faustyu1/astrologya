package external

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// apodBaseURL — страница APOD на сайте NASA Science. Это HTML, а не API:
// картинку и название берём из мета-тегов страницы (og:image, og:title).
const apodBaseURL = "https://science.nasa.gov/apod/"

// APOD — Astronomy Picture of the Day. media_type бывает image и video:
// постим только картинку, поэтому video не отбрасываем на уровне парсера —
// решение о вложении принимает вызывающий код.
type APOD struct {
	Date        string
	Title       string
	Explanation string
	URL         string
	MediaType   string
}

type APODClient struct {
	http    *http.Client
	baseURL string
}

func NewAPODClient(httpClient *http.Client) *APODClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &APODClient{http: httpClient, baseURL: apodBaseURL}
}

// SetBaseURL переопределяет адрес страницы. Нужен только тестам.
func (c *APODClient) SetBaseURL(u string) { c.baseURL = u }

// ForDate возвращает APOD. Страница показывает только сегодняшнюю картинку,
// поэтому дата не уходит в запрос: sky-пост всегда просит текущий день.
func (c *APODClient) ForDate(ctx context.Context, _ time.Time) (*APOD, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("apod: build request: %w", err)
	}
	// Без браузерного User-Agent часть CDN отвечает заглушкой.
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; astrologya-bot)")
	req.Header.Set("Accept", "text/html")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apod: do request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("apod: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apod: status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	return parseAPODPage(string(body), resp.Request.URL)
}

var (
	metaTagRe  = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	metaAttrRe = regexp.MustCompile(`(?is)\b(property|name|content)\s*=\s*("[^"]*"|'[^']*')`)
	titleTagRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

// parseAPODPage достаёт картинку дня из мета-тегов страницы.
func parseAPODPage(page string, base *url.URL) (*APOD, error) {
	meta := map[string]string{}
	for _, tag := range metaTagRe.FindAllString(page, -1) {
		var key, content string
		for _, m := range metaAttrRe.FindAllStringSubmatch(tag, -1) {
			v := html.UnescapeString(strings.Trim(m[2], `"'`))
			if strings.EqualFold(m[1], "content") {
				content = v
			} else {
				key = strings.ToLower(v)
			}
		}
		if _, seen := meta[key]; key != "" && !seen {
			meta[key] = strings.TrimSpace(content)
		}
	}

	img := firstNonEmpty(meta["og:image"], meta["og:image:secure_url"], meta["twitter:image"])
	if img == "" {
		return nil, fmt.Errorf("apod: no og:image on page")
	}
	if u, err := base.Parse(img); err == nil {
		img = u.String()
	}

	title := firstNonEmpty(meta["og:title"], meta["twitter:title"])
	if title == "" {
		if m := titleTagRe.FindStringSubmatch(page); m != nil {
			title = strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}
	// У заголовков сайта хвост вида «… - NASA Science».
	for _, sep := range []string{" - NASA Science", " – NASA Science", " | NASA Science"} {
		title = strings.TrimSuffix(title, sep)
	}

	mediaType := "image"
	if v := meta["og:video"]; v != "" || strings.HasPrefix(meta["og:type"], "video") {
		mediaType = "video"
	}

	date := meta["article:published_time"]
	if len(date) >= 10 {
		date = date[:10]
	}

	return &APOD{
		Date:        date,
		Title:       title,
		Explanation: firstNonEmpty(meta["og:description"], meta["description"]),
		URL:         img,
		MediaType:   mediaType,
	}, nil
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
