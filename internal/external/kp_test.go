package external

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestKpParsesLatestRow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[
			["time_tag","estimated_kp","kp_index","observed_kp"],
			["2026-08-08 09:00:00",2.0,"",""],
			["2026-08-08 12:00:00",3.33,"",""]
		]`))
	}))
	defer srv.Close()

	c := NewKPClient(srv.Client())
	c.SetBaseURL(srv.URL)

	got, err := c.Latest(context.Background())
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if got.Value != 3.33 {
		t.Errorf("value = %.2f, want 3.33", got.Value)
	}
	want := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	if !got.Time.Equal(want) {
		t.Errorf("time = %s, want %s", got.Time, want)
	}
}

func TestKpHandlesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := NewKPClient(srv.Client())
	c.SetBaseURL(srv.URL)

	if _, err := c.Latest(context.Background()); err == nil {
		t.Fatal("expected an error on non-200 response")
	}
}

func TestKpHandlesEmptyList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[["time_tag","estimated_kp"]]`))
	}))
	defer srv.Close()

	c := NewKPClient(srv.Client())
	c.SetBaseURL(srv.URL)

	if _, err := c.Latest(context.Background()); err == nil {
		t.Fatal("expected an error when there is no data row")
	}
}
