package content

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

type Generator struct {
	llm llm.Completer
}

func NewGenerator(c llm.Completer) *Generator { return &Generator{llm: c} }

type dailyPayload struct {
	General string   `json:"general"`
	Color   string   `json:"color"`
	Number  int      `json:"number"`
	Signs   []string `json:"signs"`
}

// validateDaily проверяет ответ модели по смыслу. Передаётся в клиент, а не
// применяется после: иначе брак вроде тринадцати знаков всплывал бы уже
// после того, как ответ принят, и ни повтора, ни перехода на следующую
// модель не случилось бы.
// Бюджет длины. Пост целиком должен влезть в 4096 символов Telegram, из
// которых около 545 съедает разметка, premium-эмодзи, подвал и реклама бота
// в конце. Отсюда: 12 × 250 + 400 + 545 ≈ 3945 — с запасом. Проверяем на
// входе, а не после рендера: модель, увидев ошибку, сократит текст сама.
const (
	maxSignRunes    = 250
	maxGeneralRunes = 400
)

func validateDaily(raw json.RawMessage) error {
	var p dailyPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("decode payload: %w", err)
	}
	if len(p.Signs) != 12 {
		return fmt.Errorf("получено %d знаков, нужно ровно 12", len(p.Signs))
	}
	if p.General == "" {
		return fmt.Errorf("пустое поле general")
	}
	if n := len([]rune(p.General)); n > maxGeneralRunes {
		return fmt.Errorf("general длиной %d символов, максимум %d", n, maxGeneralRunes)
	}
	for i, text := range p.Signs {
		if text == "" {
			return fmt.Errorf("пустой текст у знака №%d", i+1)
		}
		if n := len([]rune(text)); n > maxSignRunes {
			return fmt.Errorf("знак №%d длиной %d символов, максимум %d",
				i+1, n, maxSignRunes)
		}
	}
	return nil
}

// Daily генерирует все 12 знаков одним вызовом модели — это один запрос
// вместо двенадцати, что критично при суточной квоте.
func (g *Generator) Daily(ctx context.Context, s astro.Snapshot) (render.DailyContent, error) {
	resp, err := g.llm.Complete(ctx, llm.Request{
		System:   SystemPrompt,
		User:     FormatSnapshot(s),
		CacheKey: CacheKey("daily", s),
		Validate: validateDaily,
	})
	if err != nil {
		return render.DailyContent{}, err
	}

	// Кэш и подменённые в тестах клиенты проверку не проходили, поэтому
	// повторяем её здесь — она дешёвая.
	if err := validateDaily(resp.Content); err != nil {
		return render.DailyContent{}, fmt.Errorf("content: %w", err)
	}

	var p dailyPayload
	if err := json.Unmarshal(resp.Content, &p); err != nil {
		return render.DailyContent{}, fmt.Errorf("content: decode daily payload: %w", err)
	}

	out := render.DailyContent{
		General:     p.General,
		ColorOfDay:  p.Color,
		NumberOfDay: p.Number,
	}
	for i, text := range p.Signs {
		if text == "" {
			return render.DailyContent{}, fmt.Errorf("content: sign %d is empty", i)
		}
		out.Signs[i] = text
	}
	return out, nil
}

// FallbackContent собирает пост без участия LLM. Астрономия посчитана
// локально и доступна всегда, поэтому при отказе модели канал не молчит.
func FallbackContent(s astro.Snapshot) render.DailyContent {
	c := render.DailyContent{
		General: fmt.Sprintf(
			"Сегодня Луна в знаке %s, %d лунный день, освещённость %.0f%%. "+
				"День для спокойных дел и внимательности к деталям.",
			s.Moon.Sign, s.Moon.LunarDay, s.Moon.Illumination*100),
		ColorOfDay:  "серебристый",
		NumberOfDay: s.Moon.LunarDay%9 + 1,
	}

	for i := range c.Signs {
		c.Signs[i] = fmt.Sprintf(
			"Луна идёт по знаку %s — фон дня общий для всех. "+
				"Занимайся тем, что уже начато, новых обязательств лучше не брать.",
			s.Moon.Sign)
	}
	return c
}
