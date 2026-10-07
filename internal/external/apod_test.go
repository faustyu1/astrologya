package external

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const apodPage = `<!doctype html><html><head>
<title>Галактика в Деве - NASA Science</title>
<meta property="og:type" content="article" />
<meta property="og:title" content="Галактика в Деве &amp; соседи - NASA Science" />
<meta content="/wp-content/uploads/2026/10/galaxy.jpg" property="og:image" />
<meta property="og:description" content="Красивая картинка." />
<meta property="article:published_time" content="2026-10-07T04:00:00+00:00" />
</head><body><img src="/other.png"></body></html>`

func serve(t *testing.T, status int, body string) *APODClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c := NewAPODClient(srv.Client())
	c.SetBaseURL(srv.URL + "/apod/")
	return c
}

func TestAPODParsesPage(t *testing.T) {
	c := serve(t, http.StatusOK, apodPage)

	got, err := c.ForDate(context.Background(), time.Now())
	if err != nil {
		t.Fatalf("ForDate: %v", err)
	}
	if got.Title != "Галактика в Деве & соседи" {
		t.Errorf("title = %q", got.Title)
	}
	if got.URL == "" || got.URL[:4] != "http" || got.URL[len(got.URL)-10:] != "galaxy.jpg" {
		t.Errorf("url = %q, want absolute og:image", got.URL)
	}
	if got.MediaType != "image" || got.Date != "2026-10-07" || got.Explanation != "Красивая картинка." {
		t.Errorf("APOD = %#v", got)
	}
}

func TestAPODVideoIsStillParsed(t *testing.T) {
	c := serve(t, http.StatusOK, `<meta property="og:image" content="https://x/thumb.jpg">
<meta property="og:video" content="https://youtu.be/abc"><meta property="og:title" content="Видео">`)

	got, err := c.ForDate(context.Background(), time.Now())
	if err != nil {
		t.Fatalf("ForDate: %v", err)
	}
	if got.MediaType != "video" {
		t.Errorf("media_type = %q, want video", got.MediaType)
	}
}

func TestAPODHandlesHTTPError(t *testing.T) {
	c := serve(t, http.StatusTooManyRequests, "rate limit")

	if _, err := c.ForDate(context.Background(), time.Now()); err == nil {
		t.Fatal("expected an error on non-200 response")
	}
}

func TestAPODHandlesPageWithoutImage(t *testing.T) {
	c := serve(t, http.StatusOK, `<html><head><title>Пусто</title></head></html>`)

	if _, err := c.ForDate(context.Background(), time.Now()); err == nil {
		t.Fatal("expected an error when the page has no og:image")
	}
}
