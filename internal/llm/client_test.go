package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractJSONHandlesDirtyOutput(t *testing.T) {
	for name, raw := range map[string]string{
		"plain":        `{"a":1}`,
		"fenced":       "```json\n{\"a\":1}\n```",
		"bare fence":   "```\n{\"a\":1}\n```",
		"with preface": "Конечно! Вот результат:\n{\"a\":1}\nГотово.",
		"nested":       `тест {"a":1,"b":{"c":[1,2]}} хвост`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ExtractJSON(raw)
			if err != nil {
				t.Fatalf("ExtractJSON: %v", err)
			}
			var v map[string]any
			if err := json.Unmarshal(got, &v); err != nil {
				t.Fatalf("result is not valid JSON: %v (%s)", err, got)
			}
			if v["a"] != float64(1) {
				t.Errorf("a = %v, want 1", v["a"])
			}
		})
	}
}

func TestExtractJSONRejectsGarbage(t *testing.T) {
	if _, err := ExtractJSON("никакого джейсона тут нет"); err == nil {
		t.Fatal("expected an error for input without JSON")
	}
}

func TestCompleteFallsBackToNextModel(t *testing.T) {
	var tried []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		tried = append(tried, body.Model)

		if body.Model == "bad/model:free" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "```json\n{\"general\":\"ок\"}\n```"}},
			},
		}
		json.NewEncoder(w).Encode(reply)
	}))
	defer srv.Close()

	c := NewClient("key", []string{"bad/model:free", "good/model:free"}, srv.Client())
	c.SetBaseURL(srv.URL)

	resp, err := c.Complete(context.Background(), Request{System: "s", User: "u"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Model != "good/model:free" {
		t.Errorf("model = %s, want good/model:free", resp.Model)
	}
	if len(tried) != 2 || tried[0] != "bad/model:free" {
		t.Errorf("tried = %v, want the bad model first", tried)
	}
	if !strings.Contains(string(resp.Content), "ок") {
		t.Errorf("content = %s, want the extracted JSON", resp.Content)
	}
}

func TestCompleteFailsWhenEveryModelFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewClient("key", []string{"a:free", "b:free"}, srv.Client())
	c.SetBaseURL(srv.URL)

	if _, err := c.Complete(context.Background(), Request{System: "s", User: "u"}); err == nil {
		t.Fatal("expected an error when all models fail")
	}
}
