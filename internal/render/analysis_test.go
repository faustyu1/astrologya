package render

import (
	"bytes"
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

	out, err := RenderAnalysis(a, NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderAnalysis: %v", err)
	}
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

// Оплаченный заказ обязан дойти: слишком длинный разбор режется по блокам,
// а не превращается в ошибку доставки.
func TestRenderAnalysisTruncatesInsteadOfFailing(t *testing.T) {
	a := sampleAnalysis()
	for i := 0; i < 60; i++ {
		a.Blocks = append(a.Blocks, AnalysisBlock{
			Head: "Блок",
			Text: strings.Repeat("длинный текст разбора ", 20),
		})
	}

	out, err := RenderAnalysis(a, NewEmojiRenderer(false))
	if err != nil {
		t.Fatalf("RenderAnalysis: %v", err)
	}
	if n := len([]rune(out)); n > TelegramMessageLimit {
		t.Fatalf("output = %d runes, limit %d", n, TelegramMessageLimit)
	}
	if !strings.Contains(out, "полный текст в PDF") {
		t.Error("truncation must be visible to the reader")
	}
	if !strings.Contains(out, a.Note) {
		t.Error("note must survive truncation")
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
