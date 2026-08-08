package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func TestCompleteRetriesWhenValidationFails(t *testing.T) {
	var prompts []string
	attempt := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "user" {
				prompts = append(prompts, m.Content)
			}
		}

		attempt++
		// Первый ответ содержит лишний элемент, второй — правильный.
		signs := `["a","b","c"]`
		if attempt > 1 {
			signs = `["a","b"]`
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": `{"signs":` + signs + `}`}},
			},
		})
	}))
	defer srv.Close()

	wantTwo := func(raw json.RawMessage) error {
		var p struct {
			Signs []string `json:"signs"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		if len(p.Signs) != 2 {
			return fmt.Errorf("got %d signs, want 2", len(p.Signs))
		}
		return nil
	}

	c := NewClient("key", []string{"only/model:free"}, srv.Client())
	c.SetBaseURL(srv.URL)

	resp, err := c.Complete(context.Background(),
		Request{System: "s", User: "исходный запрос", Validate: wantTwo})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if !strings.Contains(string(resp.Content), `"b"`) {
		t.Errorf("content = %s, want the corrected answer", resp.Content)
	}
	if attempt != 2 {
		t.Errorf("made %d attempts, want 2", attempt)
	}
	if len(prompts) != 2 {
		t.Fatalf("captured %d prompts, want 2", len(prompts))
	}
	if !strings.Contains(prompts[1], "got 3 signs, want 2") {
		t.Errorf("the retry prompt must carry the validation error, got:\n%s", prompts[1])
	}
}

func TestCompleteMovesToNextModelWhenValidationKeepsFailing(t *testing.T) {
	var tried []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		tried = append(tried, body.Model)

		content := `{"ok":false}`
		if body.Model == "good/model:free" {
			content = `{"ok":true}`
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": content}}},
		})
	}))
	defer srv.Close()

	mustBeOK := func(raw json.RawMessage) error {
		var p struct {
			OK bool `json:"ok"`
		}
		json.Unmarshal(raw, &p)
		if !p.OK {
			return errors.New("not ok")
		}
		return nil
	}

	c := NewClient("key", []string{"bad/model:free", "good/model:free"}, srv.Client())
	c.SetBaseURL(srv.URL)

	resp, err := c.Complete(context.Background(), Request{System: "s", User: "u", Validate: mustBeOK})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Model != "good/model:free" {
		t.Errorf("model = %s, want good/model:free", resp.Model)
	}
	// Плохая модель получает две попытки, затем очередь переходит к следующей.
	if len(tried) != 3 {
		t.Errorf("tried = %v, want two attempts on the bad model then the good one", tried)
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
