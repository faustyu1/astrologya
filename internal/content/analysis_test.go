package content

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
)

// fakeCompleter отдаёт заранее заданный ответ и запоминает запрос.
type fakeCompleter struct {
	reply json.RawMessage
	err   error
	last  llm.Request
}

func (f *fakeCompleter) Complete(_ context.Context, r llm.Request) (llm.Response, error) {
	f.last = r
	if f.err != nil {
		return llm.Response{}, f.err
	}
	if r.Validate != nil {
		if err := r.Validate(f.reply); err != nil {
			return llm.Response{}, err
		}
	}
	return llm.Response{Content: f.reply, Model: "fake"}, nil
}

func sampleRequest() AnalysisRequest {
	return AnalysisRequest{
		Kind:  "natal",
		Title: "Натальная карта",
		Task:  "Разбери карту.",
		Facts: "ДАННЫЕ РОЖДЕНИЯ: 15.05.1990, Москва (Europe/Moscow)\n",
		Note:  TimeUnknownNote,
	}
}

func validReply() json.RawMessage {
	return json.RawMessage(`{
		"intro": "Вступление к разбору.",
		"blocks": [
			{"head": "Солнце", "text": "Первый блок."},
			{"head": "Луна", "text": "Второй блок."},
			{"head": "Меркурий", "text": "Третий блок."}
		]
	}`)
}

func TestAnalysisKeepsOurTitleAndNote(t *testing.T) {
	c := &fakeCompleter{reply: validReply()}
	g := NewGenerator(c)

	got, err := g.Analysis(context.Background(), sampleRequest())
	if err != nil {
		t.Fatalf("Analysis: %v", err)
	}
	if got.Title != "Натальная карта" {
		t.Errorf("title = %q, want the one we set", got.Title)
	}
	// Оговорку пишем мы, а не модель: она про честность расчёта.
	if got.Note != TimeUnknownNote {
		t.Errorf("note = %q, want %q", got.Note, TimeUnknownNote)
	}
	if len(got.Blocks) != 3 {
		t.Fatalf("blocks = %d, want 3", len(got.Blocks))
	}
	if !strings.Contains(c.last.User, "ДАННЫЕ РОЖДЕНИЯ") {
		t.Error("facts must reach the prompt")
	}
}

func TestAnalysisRejectsTooFewBlocks(t *testing.T) {
	c := &fakeCompleter{reply: json.RawMessage(
		`{"intro":"Вступление.","blocks":[{"head":"H","text":"T"}]}`)}
	g := NewGenerator(c)

	if _, err := g.Analysis(context.Background(), sampleRequest()); err == nil {
		t.Fatal("one block accepted, want rejection")
	}
}

func TestAnalysisRejectsOverlongBlock(t *testing.T) {
	long := strings.Repeat("а", maxBlockRunes+1)
	body, err := json.Marshal(map[string]any{
		"intro": "Вступление.",
		"blocks": []map[string]string{
			{"head": "1", "text": long},
			{"head": "2", "text": "ок"},
			{"head": "3", "text": "ок"},
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	g := NewGenerator(&fakeCompleter{reply: body})
	if _, err := g.Analysis(context.Background(), sampleRequest()); err == nil {
		t.Fatal("overlong block accepted, want rejection")
	}
}

// Заказ оплачен: отказ модели не должен оставить человека ни с чем.
func TestFallbackAnalysisCarriesTheNumbers(t *testing.T) {
	r := sampleRequest()
	got := FallbackAnalysis(r)

	if got.Title != r.Title {
		t.Errorf("title = %q, want %q", got.Title, r.Title)
	}
	if len(got.Blocks) == 0 || !strings.Contains(got.Blocks[0].Text, "ДАННЫЕ РОЖДЕНИЯ") {
		t.Error("fallback must carry the computed facts")
	}
	if !strings.Contains(got.Note, TimeUnknownNote) {
		t.Error("fallback must keep the time-unknown note")
	}
	if !strings.Contains(got.Note, "недоступен") {
		t.Error("fallback must say the text generator was unavailable")
	}
}

func TestAnalysisCacheKeyDependsOnFacts(t *testing.T) {
	a := sampleRequest()
	b := sampleRequest()
	b.Facts += "лишний факт"

	if AnalysisCacheKey(a) == AnalysisCacheKey(b) {
		t.Fatal("different facts must produce different cache keys")
	}
	if !strings.HasPrefix(AnalysisCacheKey(a), "natal:") {
		t.Errorf("cache key = %q, want the kind prefix", AnalysisCacheKey(a))
	}
}

func TestFormatNatalHidesHousesWhenTimeUnknown(t *testing.T) {
	n := astro.NatalChart{
		Bodies:      []astro.BodyPos{{Body: astro.Sun, Longitude: 10, Sign: astro.Aries, Degree: 10}},
		TimeUnknown: true,
	}
	out := FormatNatal(n)

	if strings.Contains(out, "АСЦЕНДЕНТ") || strings.Contains(out, "КУСПИДЫ") {
		t.Error("houses must be absent when the birth time is unknown")
	}
	if !strings.Contains(out, "ВРЕМЯ РОЖДЕНИЯ НЕИЗВЕСТНО") {
		t.Error("prompt must state the unknown birth time")
	}
}

func TestFormatNatalPlacesBodiesInHouses(t *testing.T) {
	houses := make([]float64, 12)
	for i := range houses {
		houses[i] = float64(i * 30)
	}
	n := astro.NatalChart{
		Bodies:    []astro.BodyPos{{Body: astro.Sun, Longitude: 95, Sign: astro.Cancer, Degree: 5}},
		Houses:    houses,
		Ascendant: 0,
		MC:        270,
	}

	out := FormatNatal(n)
	if !strings.Contains(out, "4 дом") {
		t.Errorf("Sun at 95° with 30°-wide houses must land in house 4:\n%s", out)
	}
	if !strings.Contains(out, "АСЦЕНДЕНТ") {
		t.Error("ascendant must be present for a timed chart")
	}
}

func TestFormatTransitsNamesTheExactTime(t *testing.T) {
	at := time.Date(2026, 8, 12, 15, 30, 0, 0, time.UTC)
	out := FormatTransits([]astro.Aspect{
		{A: astro.Mars, B: astro.Sun, Kind: astro.Square, Orb: 0.4, Exact: &at},
	}, time.UTC)

	if !strings.Contains(out, "12.08 15:30") {
		t.Errorf("transit time missing:\n%s", out)
	}
	if !strings.Contains(out, "натальному") {
		t.Errorf("transit must be phrased against the natal body:\n%s", out)
	}
}

func TestFormatTransitsWithoutAspects(t *testing.T) {
	if out := FormatTransits(nil, time.UTC); !strings.Contains(out, "точных аспектов к карте нет") {
		t.Errorf("empty transits must be stated explicitly: %q", out)
	}
}
