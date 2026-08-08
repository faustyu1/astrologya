package external

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNominatimSearchParsesResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("q"); got != "Москва" {
			t.Errorf("q = %q, want Москва", got)
		}
		if ua := r.Header.Get("User-Agent"); ua == "" {
			t.Error("User-Agent must be set for Nominatim")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[
			{"display_name":"Москва, Россия","lat":"55.7558","lon":"37.6173","type":"city"},
			{"display_name":"Москва, Техас, США","lat":"46.7324","lon":"-117.0002","type":"town"}
		]`))
	}))
	defer srv.Close()

	c := NewNominatimClient("astrologya-test/1.0", srv.Client())
	c.SetBaseURL(srv.URL)

	got, err := c.Search(context.Background(), "Москва")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("results = %d, want 2", len(got))
	}
	if got[0].DisplayName != "Москва, Россия" || got[0].Lat != 55.7558 || got[0].Lon != 37.6173 {
		t.Errorf("first = %#v, want Moscow", got[0])
	}
	if got[0].Type != "city" {
		t.Errorf("type = %q, want city", got[0].Type)
	}
}

func TestNominatimSearchHandlesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limit", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := NewNominatimClient("test/1.0", srv.Client())
	c.SetBaseURL(srv.URL)

	if _, err := c.Search(context.Background(), "Москва"); err == nil {
		t.Fatal("expected an error on non-200")
	}
}

func TestNominatimSearchSkipsMalformedCoords(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[
			{"display_name":"Плохие координаты","lat":"abc","lon":"37.6","type":"city"},
			{"display_name":"Норма","lat":"55.7","lon":"37.6","type":"city"}
		]`))
	}))
	defer srv.Close()

	c := NewNominatimClient("test/1.0", srv.Client())
	c.SetBaseURL(srv.URL)

	got, err := c.Search(context.Background(), "что-то")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("results = %d, want 1 (bad coords skipped)", len(got))
	}
}
