package external

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAPODParsesValidResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("api_key"); got != "test-key" {
			t.Errorf("api_key = %q, want test-key", got)
		}
		if got := r.URL.Query().Get("date"); got != "2026-08-08" {
			t.Errorf("date = %q, want 2026-08-08", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"date":"2026-08-08","title":"Галактика","explanation":"Красивая картинка.","url":"https://example.org/apod.jpg","media_type":"image"}`))
	}))
	defer srv.Close()

	c := NewAPODClient("test-key", srv.Client())
	c.SetBaseURL(srv.URL)

	got, err := c.ForDate(context.Background(), time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ForDate: %v", err)
	}
	if got.Title != "Галактика" || got.URL != "https://example.org/apod.jpg" {
		t.Errorf("APOD = %#v", got)
	}
	if got.MediaType != "image" {
		t.Errorf("media_type = %q, want image", got.MediaType)
	}
}

func TestAPODVideoIsStillParsed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"date":"2026-08-08","title":"Видео","explanation":"","url":"https://youtu.be/abc","media_type":"video"}`))
	}))
	defer srv.Close()

	c := NewAPODClient("k", srv.Client())
	c.SetBaseURL(srv.URL)

	got, err := c.ForDate(context.Background(), time.Date(2026, 8, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ForDate: %v", err)
	}
	if got.MediaType != "video" {
		t.Errorf("media_type = %q, want video", got.MediaType)
	}
}

func TestAPODHandlesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limit", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := NewAPODClient("k", srv.Client())
	c.SetBaseURL(srv.URL)

	if _, err := c.ForDate(context.Background(), time.Now()); err == nil {
		t.Fatal("expected an error on non-200 response")
	}
}

func TestAPODHandlesGarbageBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`not json`))
	}))
	defer srv.Close()

	c := NewAPODClient("k", srv.Client())
	c.SetBaseURL(srv.URL)

	if _, err := c.ForDate(context.Background(), time.Now()); err == nil {
		t.Fatal("expected an error on garbage body")
	}
}
