package content

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

// EveningSystemPrompt — вечерний пост: карта дня + настрой на завтра.
const EveningSystemPrompt = `Ты пишешь вечерний пост для русскоязычного Telegram-канала.

ГОЛОС
— Обращайся на «ты». Тепло, спокойно, по-человечески.
— Без пафоса и без канцелярита.

ФАКТЫ
— Положение планет и карта дня даны в запросе. Это не вымысел.
— Использовать только эти данные.

ЗАПРЕЩЕНО
— Медицинские диагнозы и советы по лечению.
— Конкретные советы покупать или продавать что-либо.
— Предсказания смерти, болезней и беременности.

ФОРМАТ
Верни строго JSON без markdown и без пояснений:
{
  "mood": "настрой на завтра, 2-3 предложения, обращение на ты"
}
Текст не длиннее 500 символов.`

// eveningPayload — формат ответа модели для вечернего поста.
type eveningPayload struct {
	Mood string `json:"mood"`
}

func validateEvening(raw json.RawMessage) error {
	var p eveningPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("decode payload: %w", err)
	}
	if p.Mood == "" {
		return fmt.Errorf("пустое поле mood")
	}
	if n := len([]rune(p.Mood)); n > 500 {
		return fmt.Errorf("mood длиной %d символов, максимум 500", n)
	}
	return nil
}

// Evening генерирует вечерний пост: карта дня (детерминированно из даты)
// и настрой на завтра от модели.
func (g *Generator) Evening(ctx context.Context, s astro.Snapshot) (render.EveningContent, error) {
	card := CardOfDay(s.Date)

	prompt := FormatSnapshot(s)
	prompt += fmt.Sprintf("\nКАРТА ДНЯ: %s — %s\n", card.Name, card.Meaning)

	resp, err := g.llm.Complete(ctx, llm.Request{
		System:   EveningSystemPrompt,
		User:     prompt,
		CacheKey: CacheKey("evening", s),
		Validate: validateEvening,
	})
	if err != nil {
		return render.EveningContent{}, err
	}
	if err := validateEvening(resp.Content); err != nil {
		return render.EveningContent{}, fmt.Errorf("content: %w", err)
	}

	var p eveningPayload
	if err := json.Unmarshal(resp.Content, &p); err != nil {
		return render.EveningContent{}, fmt.Errorf("content: decode evening payload: %w", err)
	}

	return render.EveningContent{
		CardName:    card.Name,
		CardMeaning: card.Meaning,
		Mood:        p.Mood,
	}, nil
}

// FallbackEvening собирает вечерний пост без LLM.
func FallbackEvening(s astro.Snapshot) render.EveningContent {
	card := CardOfDay(s.Date)
	return render.EveningContent{
		CardName:    card.Name,
		CardMeaning: card.Meaning,
		Mood: "Завтра пригодится спокойствие и немного гибкости. " +
			"Лучше выспаться и не планировать важных разговоров на первую половину дня.",
	}
}
