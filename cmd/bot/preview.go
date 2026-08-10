package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
	"github.com/faustyu/astrologya/internal/external"
	"github.com/faustyu/astrologya/internal/llm"
	"github.com/faustyu/astrologya/internal/render"
)

// preview считает небо на сегодня и печатает пост в консоль, ничего не
// отправляя. Telegram и база не нужны, поэтому режим работает на пустом
// конфиге — им удобно смотреть завтрашний пост до публикации.
//
// Если заданы OPENROUTER_API_KEY и OPENROUTER_MODELS, дополнительно
// дёргается модель. Клиент берётся без Guard: разовый ручной прогон не
// должен зависеть от базы, в которой живут кэш и счётчик квоты.
func preview(ctx context.Context) error {
	ephePath := os.Getenv("SWE_EPHE_PATH")
	if ephePath == "" {
		ephePath = "/ephe"
	}

	ephe := astro.NewEphemeris(ephePath)
	defer ephe.Close()

	day := time.Now().In(astro.Moscow.TZ).Truncate(24 * time.Hour)
	if v := os.Getenv("PREVIEW_DATE"); v != "" {
		parsed, err := time.ParseInLocation("2006-01-02", v, astro.Moscow.TZ)
		if err != nil {
			return fmt.Errorf("PREVIEW_DATE: %w", err)
		}
		day = parsed
	}

	snapshot, err := ephe.DailySnapshot(day, astro.Moscow)
	if err != nil {
		return err
	}

	kind := os.Getenv("PREVIEW_KIND")
	if kind == "" {
		kind = "daily"
	}

	section("ЧТО УХОДИТ В ПРОМПТ")
	fmt.Println(content.FormatSnapshot(snapshot))

	var gen *content.Generator
	key, models := os.Getenv("OPENROUTER_API_KEY"), os.Getenv("OPENROUTER_MODELS")
	if key != "" && models != "" {
		timeout := llm.DefaultTimeout
		if v := os.Getenv("LLM_TIMEOUT"); v != "" {
			parsed, err := time.ParseDuration(v)
			if err != nil {
				return fmt.Errorf("LLM_TIMEOUT: %w", err)
			}
			timeout = parsed
		}
		fmt.Printf("\n… спрашиваю модель (%s), таймаут %s\n", models, timeout)
		gen = content.NewGenerator(llm.NewClient(splitList(key), splitList(models),
			&http.Client{Timeout: timeout}))
	} else {
		fmt.Println("! OPENROUTER_API_KEY или OPENROUTER_MODELS не заданы — модель не вызывалась")
	}

	emoji := render.NewEmojiRenderer(false)

	switch kind {
	case "sky":
		return previewSky(gen, snapshot, emoji)
	case "evening":
		return previewEvening(gen, snapshot, emoji)
	default:
		return previewDaily(gen, snapshot, emoji)
	}
}

func previewDaily(gen *content.Generator, snapshot astro.Snapshot, emoji *render.EmojiRenderer) error {
	daily := content.FallbackContent(snapshot)
	label := "РЕЗЕРВНЫЙ ПОСТ (без обращения к модели)"
	if gen != nil {
		generated, err := gen.Daily(context.Background(), snapshot)
		if err != nil {
			fmt.Printf("\n! модель недоступна (%v), показываю резервный текст\n", err)
		} else {
			daily, label = generated, "ПОСТ ОТ МОДЕЛИ"
		}
	}

	text, err := render.RenderDaily(snapshot, daily, emoji, os.Getenv("TELEGRAM_BOT_USERNAME"))
	if err != nil {
		return err
	}

	section(fmt.Sprintf("%s — %d символов из %d",
		label, len([]rune(text)), render.TelegramMessageLimit))
	fmt.Println(text)
	return nil
}

func previewSky(gen *content.Generator, snapshot astro.Snapshot, emoji *render.EmojiRenderer) error {
	var kp *external.KpReading
	if gen == nil {
		kp = nil
	} else if v := os.Getenv("Kp"); v != "" {
		var f float64
		if _, err := fmt.Sscanf(v, "%f", &f); err == nil {
			kp = &external.KpReading{Value: f}
		}
	}

	sky := content.FallbackSky(snapshot, nil, kp)
	label := "РЕЗЕРВНЫЙ ПОСТ (без обращения к модели)"
	if gen != nil {
		generated, err := gen.Sky(context.Background(), snapshot, nil, kp)
		if err != nil {
			fmt.Printf("\n! модель недоступна (%v), показываю резервный текст\n", err)
		} else {
			sky, label = generated, "ПОСТ ОТ МОДЕЛИ"
		}
	}

	caption, err := render.RenderSky(sky, emoji, os.Getenv("TELEGRAM_BOT_USERNAME"))
	if err != nil {
		return err
	}

	section(fmt.Sprintf("%s — %d символов из %d",
		label, len([]rune(caption)), render.PhotoCaptionLimit))
	fmt.Println(caption)
	if sky.Photo != nil {
		fmt.Printf("\n[фото: %s]\n", sky.Photo.URL)
	}
	return nil
}

func previewEvening(gen *content.Generator, snapshot astro.Snapshot, emoji *render.EmojiRenderer) error {
	evening := content.FallbackEvening(snapshot)
	label := "РЕЗЕРВНЫЙ ПОСТ (без обращения к модели)"
	if gen != nil {
		generated, err := gen.Evening(context.Background(), snapshot)
		if err != nil {
			fmt.Printf("\n! модель недоступна (%v), показываю резервный текст\n", err)
		} else {
			evening, label = generated, "ПОСТ ОТ МОДЕЛИ"
		}
	}

	text, err := render.RenderEvening(snapshot, evening, emoji, os.Getenv("TELEGRAM_BOT_USERNAME"))
	if err != nil {
		return err
	}

	section(fmt.Sprintf("%s — %d символов из %d",
		label, len([]rune(text)), render.TelegramMessageLimit))
	fmt.Println(text)
	return nil
}

func section(title string) {
	fmt.Printf("\n===== %s =====\n", title)
}

// splitList повторяет разбор списков через запятую из config, который в
// этом режиме не загружается: так задаются и модели, и ключи.
func splitList(v string) []string {
	var out []string
	for _, m := range strings.Split(v, ",") {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out
}
