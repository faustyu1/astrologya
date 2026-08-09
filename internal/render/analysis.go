package render

import (
	"fmt"
	"html"
	"strings"
)

// Analysis — персональный разбор: заголовок, вступление и смысловые блоки.
// Одна и та же структура уходит и в сообщение, и в PDF, поэтому разметки
// внутри неё нет — только текст.
type Analysis struct {
	Title  string
	Intro  string
	Blocks []AnalysisBlock
	// Note — честная оговорка, например «без точного времени дома не
	// рассчитаны». Печатается в конце, отдельно от текста модели.
	Note string
}

type AnalysisBlock struct {
	Head string
	Text string
}

// RenderAnalysis собирает разбор в одно или несколько сообщений.
//
// Разбор длиннее поста и в 4096 символов Telegram помещается не всегда.
// Резать его нельзя: человек заплатил за весь текст, а PDF есть не у всех
// товаров. Поэтому блоки раскладываются по сообщениям целиком — граница
// проходит между блоками, а не посреди предложения.
func RenderAnalysis(a Analysis, e *EmojiRenderer) ([]string, error) {
	if a.Title == "" {
		return nil, fmt.Errorf("render: analysis has no title")
	}

	var head strings.Builder
	fmt.Fprintf(&head, "%s <b>%s</b>\n\n", e.Render("info"), html.EscapeString(a.Title))
	if a.Intro != "" {
		head.WriteString(html.EscapeString(a.Intro))
		head.WriteString("\n\n")
	}

	parts := []string{head.String()}
	appendChunk := func(chunk string) {
		last := len(parts) - 1
		if len([]rune(parts[last]))+len([]rune(chunk)) <= TelegramMessageLimit {
			parts[last] += chunk
			return
		}
		// Блок не влез в текущее сообщение — начинаем следующее. Если он
		// не влезает и в пустое, режем по границе символов: это уже
		// аварийный случай, но потерять текст хуже.
		for len([]rune(chunk)) > TelegramMessageLimit {
			r := []rune(chunk)
			parts = append(parts, string(r[:TelegramMessageLimit]))
			chunk = string(r[TelegramMessageLimit:])
		}
		parts = append(parts, chunk)
	}

	for _, block := range a.Blocks {
		var b strings.Builder
		if block.Head != "" {
			fmt.Fprintf(&b, "<b>%s</b>\n", html.EscapeString(block.Head))
		}
		b.WriteString(html.EscapeString(block.Text))
		b.WriteString("\n\n")
		appendChunk(b.String())
	}

	if a.Note != "" {
		appendChunk("<i>" + html.EscapeString(a.Note) + "</i>")
	}

	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimRight(p, "\n"); p != "" {
			out = append(out, p)
		}
	}
	return out, nil
}
