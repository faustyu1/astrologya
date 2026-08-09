package render

import (
	"bytes"
	_ "embed"
	"fmt"

	"github.com/go-pdf/fpdf"
)

// Шрифты вшиты в бинарник: PDF с кириллицей требует TTF, а тянуть его из
// файловой системы рантайм-образа — лишняя зависимость от сборки.
//
//go:embed fonts/DejaVuSans.ttf
var fontRegular []byte

//go:embed fonts/DejaVuSans-Bold.ttf
var fontBold []byte

const (
	pdfFont       = "DejaVu"
	pdfMargin     = 18.0
	pdfLineHeight = 6.0
)

// RenderPDF собирает PDF разбора: заголовок, вступление, блоки и оговорка.
func RenderPDF(a Analysis) ([]byte, error) {
	if a.Title == "" {
		return nil, fmt.Errorf("render: analysis has no title")
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(pdfMargin, pdfMargin, pdfMargin)
	pdf.SetAutoPageBreak(true, pdfMargin)
	pdf.AddUTF8FontFromBytes(pdfFont, "", fontRegular)
	pdf.AddUTF8FontFromBytes(pdfFont, "B", fontBold)
	pdf.AddPage()

	pdf.SetFont(pdfFont, "B", 18)
	pdf.MultiCell(0, 9, a.Title, "", "L", false)
	pdf.Ln(3)

	if a.Intro != "" {
		pdf.SetFont(pdfFont, "", 11)
		pdf.MultiCell(0, pdfLineHeight, a.Intro, "", "L", false)
		pdf.Ln(3)
	}

	for _, block := range a.Blocks {
		if block.Head != "" {
			pdf.SetFont(pdfFont, "B", 13)
			pdf.MultiCell(0, 7, block.Head, "", "L", false)
		}
		if block.Text != "" {
			pdf.SetFont(pdfFont, "", 11)
			pdf.MultiCell(0, pdfLineHeight, block.Text, "", "L", false)
		}
		pdf.Ln(3)
	}

	if a.Note != "" {
		pdf.SetFont(pdfFont, "", 9)
		pdf.MultiCell(0, 5, a.Note, "", "L", false)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("render: pdf: %w", err)
	}
	return buf.Bytes(), nil
}
