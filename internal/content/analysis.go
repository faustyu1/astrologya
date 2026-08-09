package content

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

// AnalysisSystemPrompt — общий голос персональных разборов. Астрономия
// приходит готовой: модель её не считает и не меняет.
const AnalysisSystemPrompt = `Ты пишешь персональный астрологический разбор для одного человека.

ГОЛОС
— Обращайся на «ты». Тепло, уверенно, по-человечески.
— Без пафоса вроде «звёзды велят» и без канцелярита.
— Конкретика вместо воды. Плохо: «будьте осторожны в делах».
  Хорошо: «не подписывай ничего до 15:00 12 августа».

ФАКТЫ
— Положения планет, дома и аспекты даны в запросе. Это реальный расчёт.
— Использовать только эти данные. Ничего не выдумывать и не менять.
— Даты и время аспектов называй прямым текстом, они уже посчитаны.
— Если сказано, что время рождения неизвестно, не пиши ничего про дома,
  Асцендент и «восходящий знак».

ЗАПРЕЩЕНО
— Медицинские диагнозы и советы по лечению.
— Конкретные советы покупать или продавать что-либо.
— Предсказания смерти, болезней и беременности.
  Здоровье и деньги — только на уровне энергии и настроя.

ФОРМАТ
Верни строго JSON без markdown и без пояснений:
{
  "intro":  "2-3 предложения вступления",
  "blocks": [{"head": "подзаголовок", "text": "2-5 предложений"}]
}
Блоков от 3 до 7. Каждый текст блока не длиннее 1400 символов,
вступление не длиннее 500 символов.`

// Ограничения ответа. Разбор длиннее поста, но не бесконечен: он должен
// оставаться читаемым и укладываться в PDF на пару страниц.
const (
	maxIntroRunes = 500
	// Блок в 900 символов модели регулярно перебивали на сотню-другую, и
	// разбор уходил фолбэком из-за пустяка. Лимит подняли: длинный разбор
	// теперь просто уезжает несколькими сообщениями.
	maxBlockRunes = 1400
	minBlocks     = 3
	maxBlocks     = 7
)

// AnalysisRequest — задание на разбор. Facts собираются локально из
// эфемерид, Task объясняет модели, что именно написать.
type AnalysisRequest struct {
	Kind  string // код товара
	Title string // заголовок разбора, его пишем сами
	Task  string // что должна сделать модель
	Facts string // посчитанная астрономия
	Note  string // честная оговорка, например про неизвестное время
}

type analysisPayload struct {
	Intro  string `json:"intro"`
	Blocks []struct {
		Head string `json:"head"`
		Text string `json:"text"`
	} `json:"blocks"`
}

func validateAnalysis(raw json.RawMessage) error {
	var p analysisPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("decode payload: %w", err)
	}
	if p.Intro == "" {
		return fmt.Errorf("пустое поле intro")
	}
	if n := len([]rune(p.Intro)); n > maxIntroRunes {
		return fmt.Errorf("intro длиной %d символов, максимум %d", n, maxIntroRunes)
	}
	if len(p.Blocks) < minBlocks || len(p.Blocks) > maxBlocks {
		return fmt.Errorf("получено %d блоков, нужно от %d до %d",
			len(p.Blocks), minBlocks, maxBlocks)
	}
	for i, b := range p.Blocks {
		if b.Head == "" || b.Text == "" {
			return fmt.Errorf("блок №%d пустой", i+1)
		}
		if n := len([]rune(b.Text)); n > maxBlockRunes {
			return fmt.Errorf("блок №%d длиной %d символов, максимум %d",
				i+1, n, maxBlockRunes)
		}
	}
	return nil
}

// Analysis генерирует персональный разбор по готовым фактам.
func (g *Generator) Analysis(ctx context.Context, r AnalysisRequest) (render.Analysis, error) {
	resp, err := g.llm.Complete(ctx, llm.Request{
		System:   AnalysisSystemPrompt,
		User:     r.Task + "\n\n" + r.Facts,
		CacheKey: AnalysisCacheKey(r),
		Validate: validateAnalysis,
	})
	if err != nil {
		return render.Analysis{}, err
	}
	if err := validateAnalysis(resp.Content); err != nil {
		return render.Analysis{}, fmt.Errorf("content: %w", err)
	}

	var p analysisPayload
	if err := json.Unmarshal(resp.Content, &p); err != nil {
		return render.Analysis{}, fmt.Errorf("content: decode analysis payload: %w", err)
	}

	out := render.Analysis{Title: r.Title, Intro: p.Intro, Note: r.Note}
	for _, b := range p.Blocks {
		out.Blocks = append(out.Blocks, render.AnalysisBlock{Head: b.Head, Text: b.Text})
	}
	return out, nil
}

// FallbackAnalysis собирает разбор без модели. Заказ оплачен, поэтому
// молчать нельзя: отдаём посчитанную астрономию как есть и честно
// объясняем, что литературную часть добавим позже.
func FallbackAnalysis(r AnalysisRequest) render.Analysis {
	note := r.Note
	if note != "" {
		note += "\n"
	}
	note += "Это версия разбора без текстовой части: генератор текста был " +
		"недоступен. Все числа посчитаны точно."

	return render.Analysis{
		Title: r.Title,
		Intro: "Ниже — расчёт по твоей карте. Астрономия посчитана локально " +
			"и не зависит от внешних сервисов.",
		Blocks: []render.AnalysisBlock{{Head: "Расчёт", Text: r.Facts}},
		Note:   note,
	}
}

// AnalysisCacheKey привязывает генерацию к фактам, а не к пользователю:
// одинаковый расчёт не тратит суточную квоту дважды.
func AnalysisCacheKey(r AnalysisRequest) string {
	sum := sha256.Sum256([]byte(r.Kind + "|v1|" + r.Task + "|" + r.Facts))
	return r.Kind + ":" + hex.EncodeToString(sum[:16])
}

// BirthFacts — данные рождения в человекочитаемом виде для промпта.
type BirthFacts struct {
	Date        time.Time
	TimeUnknown bool
	Place       string
	TZ          string
}

// TimeUnknownNote — оговорка из спеки §4.2 для карт без точного времени.
const TimeUnknownNote = "Время рождения неизвестно, поэтому дома и Асцендент не рассчитаны."

// FormatBirth описывает данные рождения для промпта.
func FormatBirth(b BirthFacts) string {
	when := b.Date.Format("02.01.2006")
	if b.TimeUnknown {
		when += ", время неизвестно (расчёт на 12:00 местного времени)"
	} else {
		when += " " + b.Date.Format("15:04")
	}
	return fmt.Sprintf("ДАННЫЕ РОЖДЕНИЯ: %s, %s (%s)\n", when, b.Place, b.TZ)
}

// FormatNatal описывает натальную карту для промпта.
func FormatNatal(n astro.NatalChart) string {
	var b strings.Builder

	b.WriteString("\nНАТАЛЬНЫЕ ПОЛОЖЕНИЯ:\n")
	for _, p := range n.Bodies {
		fmt.Fprintf(&b, "- %s: %s %.1f°", p.Body, p.Sign, p.Degree)
		if p.Retrograde {
			b.WriteString(", ретроградный")
		}
		if h, ok := houseOf(n, p.Longitude); ok {
			fmt.Fprintf(&b, ", %d дом", h)
		}
		b.WriteString("\n")
	}

	if n.TimeUnknown {
		b.WriteString("\nВРЕМЯ РОЖДЕНИЯ НЕИЗВЕСТНО: дома, Асцендент и MC не рассчитаны.\n")
		return b.String()
	}

	fmt.Fprintf(&b, "\nАСЦЕНДЕНТ: %s %.1f°\n",
		astro.SignOf(n.Ascendant), astro.DegreeInSign(n.Ascendant))
	fmt.Fprintf(&b, "MC: %s %.1f°\n",
		astro.SignOf(n.MC), astro.DegreeInSign(n.MC))

	b.WriteString("КУСПИДЫ ДОМОВ:\n")
	for i, c := range n.Houses {
		fmt.Fprintf(&b, "- %d дом: %s %.1f°\n", i+1, astro.SignOf(c), astro.DegreeInSign(c))
	}

	if aspects := astro.FindAspects(n.Bodies); len(aspects) > 0 {
		b.WriteString("\nАСПЕКТЫ КАРТЫ:\n")
		for _, a := range aspects {
			fmt.Fprintf(&b, "- %s %s %s, орбис %.1f°\n", a.A, a.Kind, a.B, a.Orb)
		}
	}
	return b.String()
}

// FormatTransits описывает транзиты к натальной карте: тело в небе —
// аспект — натальное тело, с датой максимального сближения.
func FormatTransits(as []astro.Aspect, tz *time.Location) string {
	if len(as) == 0 {
		return "\nТРАНЗИТЫ: в этом окне точных аспектов к карте нет.\n"
	}

	var b strings.Builder
	b.WriteString("\nТРАНЗИТЫ К КАРТЕ (тело в небе — аспект — натальное тело):\n")
	for _, a := range as {
		fmt.Fprintf(&b, "- %s %s натальному %s, орбис %.1f°", a.A, a.Kind, a.B, a.Orb)
		if a.Exact != nil {
			fmt.Fprintf(&b, ", ближе всего %s", a.Exact.In(tz).Format("02.01 15:04"))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// FormatSynastry описывает аспекты между двумя картами.
func FormatSynastry(as []astro.Aspect) string {
	if len(as) == 0 {
		return "\nСИНАСТРИЯ: аспектов между картами в пределах орбисов нет.\n"
	}

	var b strings.Builder
	b.WriteString("\nАСПЕКТЫ МЕЖДУ КАРТАМИ (первый человек — второй человек):\n")
	for _, a := range as {
		fmt.Fprintf(&b, "- %s первого %s %s второго, орбис %.1f°\n", a.A, a.Kind, a.B, a.Orb)
	}
	return b.String()
}

// houseOf определяет дом по долготе. Куспиды идут по кругу, поэтому дом
// закрывается следующим куспидом с переходом через 0°.
func houseOf(n astro.NatalChart, lon float64) (int, bool) {
	if len(n.Houses) != 12 {
		return 0, false
	}
	for i := range n.Houses {
		from := n.Houses[i]
		to := n.Houses[(i+1)%12]
		if astro.Norm360(lon-from) < astro.Norm360(to-from) {
			return i + 1, true
		}
	}
	return 0, false
}
