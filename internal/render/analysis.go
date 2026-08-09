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

// analysisTail — сколько символов резервируется под хвост «разбор
// сокращён», когда блоки не влезают целиком.
const analysisTail = 120

// RenderAnalysis собирает HTML разбора для личного сообщения. Разбор длиннее
// поста, поэтому лишние блоки не роняют доставку, а отрезаются: оплаченный
// заказ обязан дойти. Полный текст остаётся в PDF у товаров с PDF.
func RenderAnalysis(a Analysis, e *EmojiRenderer) (string, error) {
	if a.Title == "" {
		return "", fmt.Errorf("render: analysis has no title")
	}

	var head strings.Builder
	fmt.Fprintf(&head, "%s <b>%s</b>\n\n", e.Render("info"), html.EscapeString(a.Title))
	if a.Intro != "" {
		head.WriteString(html.EscapeString(a.Intro))
		head.WriteString("\n\n")
	}

	tail := ""
	if a.Note != "" {
		tail = "<i>" + html.EscapeString(a.Note) + "</i>"
	}

	out := head.String()
	budget := TelegramMessageLimit - len([]rune(tail)) - analysisTail
	truncated := false

	for _, block := range a.Blocks {
		var b strings.Builder
		if block.Head != "" {
			fmt.Fprintf(&b, "<b>%s</b>\n", html.EscapeString(block.Head))
		}
		b.WriteString(html.EscapeString(block.Text))
		b.WriteString("\n\n")

		if len([]rune(out))+len([]rune(b.String())) > budget {
			truncated = true
			break
		}
		out += b.String()
	}

	if truncated {
		out += "<i>Разбор длиннее лимита сообщения — полный текст в PDF.</i>\n\n"
	}
	out += tail

	out = strings.TrimRight(out, "\n")
	if n := len([]rune(out)); n > TelegramMessageLimit {
		return "", fmt.Errorf("%w: %d runes", ErrTooLong, n)
	}
	return out, nil
}
