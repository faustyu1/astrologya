package render

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func sampleAnalysis() Analysis {
	return Analysis{
		Title: "Натальная карта",
		Intro: "Ты родился, когда Солнце стояло в Козероге.",
		Blocks: []AnalysisBlock{
			{Head: "Солнце", Text: "Опора на дело и результат."},
			{Head: "Луна", Text: "Спокойствие приходит через порядок."},
		},
		Note: "Без точного времени рождения дома не рассчитаны.",
	}
}

func TestRenderAnalysisEscapesModelOutput(t *testing.T) {
	a := sampleAnalysis()
	a.Blocks[0].Text = "Марс <b>жёстко</b> & прямо"

	parts, err := RenderAnalysis(a, NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderAnalysis: %v", err)
	}
	if len(parts) != 1 {
		t.Fatalf("parts = %d, want 1 for a short analysis", len(parts))
	}
	out := parts[0]
	if strings.Contains(out, "<b>жёстко</b>") {
		t.Error("model output must be escaped")
	}
	if !strings.Contains(out, "&amp;") {
		t.Error("ampersand must be escaped")
	}
	if !strings.Contains(out, "<b>Натальная карта</b>") {
		t.Error("title must be bold")
	}
	if !strings.Contains(out, a.Note) {
		t.Error("note must be present")
	}
}

func TestRenderAnalysisRequiresTitle(t *testing.T) {
	if _, err := RenderAnalysis(Analysis{}, NewEmojiRenderer(false)); err == nil {
		t.Fatal("empty analysis accepted")
	}
}

// Человек заплатил за весь текст: длинный разбор уезжает несколькими
// сообщениями, а не обрезается.
func TestRenderAnalysisSplitsInsteadOfLosingText(t *testing.T) {
	a := sampleAnalysis()
	for i := 0; i < 20; i++ {
		a.Blocks = append(a.Blocks, AnalysisBlock{
			Head: fmt.Sprintf("Блок %d", i),
			Text: strings.Repeat("длинный текст разбора ", 20),
		})
	}

	parts, err := RenderAnalysis(a, NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderAnalysis: %v", err)
	}
	if len(parts) < 2 {
		t.Fatalf("parts = %d, want the analysis split across messages", len(parts))
	}

	joined := strings.Join(parts, "\n")
	for _, part := range parts {
		if n := len([]rune(part)); n > TelegramMessageLimit {
			t.Fatalf("part is %d runes, limit %d", n, TelegramMessageLimit)
		}
	}
	// Ни один блок не должен пропасть по дороге.
	for i := 0; i < 20; i++ {
		if !strings.Contains(joined, fmt.Sprintf("Блок %d", i)) {
			t.Fatalf("block %d lost in splitting", i)
		}
	}
	if !strings.Contains(joined, a.Note) {
		t.Error("note must survive splitting")
	}
}

func TestRenderPDFProducesReadableDocument(t *testing.T) {
	data, err := RenderPDF(sampleAnalysis())
	if err != nil {
		t.Fatalf("RenderPDF: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Fatalf("output does not look like a PDF: %q", data[:min(8, len(data))])
	}
	if len(data) < 1000 {
		t.Errorf("pdf is %d bytes, suspiciously small", len(data))
	}
}

func TestRenderPDFRequiresTitle(t *testing.T) {
	if _, err := RenderPDF(Analysis{}); err == nil {
		t.Fatal("empty analysis accepted")
	}
}
