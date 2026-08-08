package content

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/external"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

// SkySystemPrompt — голос поста sky: астрономия, а не мистика.
// Событие дня и Kp приходят фактами, модель их не считает.
const SkySystemPrompt = `Ты пишешь пост «событие дня» для русскоязычного Telegram-канала об астрономии.

ГОЛОС
— Обращайся на «ты». Тепло, уверенно, по-человечески.
— Без пафоса и без канцелярита.
— Коротко и по делу: что происходит, во сколько, что из этого следует.

ФАКТЫ
— Положение планет, событие дня и Kp-индекс даны в запросе. Это реальный расчёт.
— Использовать только эти данные. Ничего не выдумывать и не менять.
— Назови событие прямым текстом и с точным временем, если оно дано.

ЗАПРЕЩЕНО
— Медицинские диагнозы и советы по лечению.
— Конкретные советы покупать или продавать что-либо.
— Предсказания смерти, болезней и беременности.
— Выходить за рамки фактов из запроса.

ФОРМАТ
Верни строго JSON без markdown и без пояснений:
{
  "text": "2-4 предложения о событии дня"
}
Текст не длиннее 600 символов.`

// skyPayload — формат ответа модели для поста sky.
type skyPayload struct {
	Text string `json:"text"`
}

func validateSky(raw json.RawMessage) error {
	var p skyPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("decode payload: %w", err)
	}
	if p.Text == "" {
		return fmt.Errorf("пустое поле text")
	}
	if n := len([]rune(p.Text)); n > 600 {
		return fmt.Errorf("text длиной %d символов, максимум 600", n)
	}
	return nil
}

// Sky генерирует текст поста sky: событие дня + Kp-индекс (если есть).
// APOD в промпт не попадает — картинка это вложение, а не содержание, но
// ссылка на неё протаскивается в контент, чтобы публикатор знал как постить.
func (g *Generator) Sky(ctx context.Context, s astro.Snapshot, apod *external.APOD, kp *external.KpReading) (render.SkyContent, error) {
	ev := astro.EventOfDay(s)

	prompt := FormatSnapshot(s)
	prompt += "\nСОБЫТИЕ ДНЯ: " + ev.Description + "\n"
	if kp != nil {
		prompt += fmt.Sprintf("Kp-индекс: %.0f (%s).\n", kp.Value, kpComment(kp.Value))
	}

	resp, err := g.llm.Complete(ctx, llm.Request{
		System:   SkySystemPrompt,
		User:     prompt,
		CacheKey: CacheKey("sky", s),
		Validate: validateSky,
	})
	if err != nil {
		return render.SkyContent{}, err
	}
	if err := validateSky(resp.Content); err != nil {
		return render.SkyContent{}, fmt.Errorf("content: %w", err)
	}

	var p skyPayload
	if err := json.Unmarshal(resp.Content, &p); err != nil {
		return render.SkyContent{}, fmt.Errorf("content: decode sky payload: %w", err)
	}

	return buildSkyContent(s, p.Text, apod, kp), nil
}

// FallbackSky собирает пост без LLM: событие дня посчитано локально,
// поэтому даже при отказе модели канал не молчит.
func FallbackSky(s astro.Snapshot, apod *external.APOD, kp *external.KpReading) render.SkyContent {
	ev := astro.EventOfDay(s)
	text := ev.Description + " День, когда небо само задаёт ритм: " +
		"успевай важное до вечера и не начинай больших дел на эмоциях."
	return buildSkyContent(s, text, apod, kp)
}

// buildSkyContent собирает готовый контент, заполняя опциональные поля.
func buildSkyContent(s astro.Snapshot, text string, apod *external.APOD, kp *external.KpReading) render.SkyContent {
	ev := astro.EventOfDay(s)

	out := render.SkyContent{
		Title: ev.Title,
		Text:  text,
	}
	if apod != nil && apod.MediaType == "image" && apod.URL != "" {
		out.Photo = &render.PhotoRef{
			URL:    apod.URL,
			Credit: "NASA · " + apod.Title,
		}
	}
	if kp != nil {
		v := kp.Value
		out.Kp = &v
		out.KpComment = kpComment(v)
	}
	return out
}

// kpComment — словесная оценка геомагнитной обстановки по Kp.
func kpComment(v float64) string {
	switch {
	case v < 3:
		return "спокойно"
	case v < 5:
		return "умеренно возбуждённо"
	case v < 7:
		return "активно, возможны полярные сияния"
	default:
		return "магнитная буря"
	}
}
