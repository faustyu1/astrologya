package render

import (
	"strings"
	"testing"

	"github.com/faustyu/astrologya/internal/astro"
)

func TestRenderPremiumProducesTgEmojiTag(t *testing.T) {
	r := NewEmojiRenderer(true)
	got := r.Render("calendar")

	if !strings.Contains(got, `<tg-emoji emoji-id="5890937706803894250">`) {
		t.Errorf("Render = %q, want a tg-emoji tag with the calendar id", got)
	}
	if !strings.Contains(got, Emojis["calendar"].Fallback) {
		t.Errorf("Render = %q, must wrap the fallback emoji as tag content", got)
	}
}

func TestRenderWithoutPremiumReturnsPlainEmoji(t *testing.T) {
	r := NewEmojiRenderer(false)
	if got := r.Render("calendar"); got != Emojis["calendar"].Fallback {
		t.Errorf("Render = %q, want plain %q", got, Emojis["calendar"].Fallback)
	}
}

func TestDisableSwitchesToFallback(t *testing.T) {
	r := NewEmojiRenderer(true)
	if !r.Enabled() {
		t.Fatal("renderer must start enabled")
	}
	r.Disable()
	if r.Enabled() {
		t.Fatal("Disable must turn premium off")
	}
	if got := r.Render("calendar"); strings.Contains(got, "tg-emoji") {
		t.Errorf("Render after Disable = %q, want a plain emoji", got)
	}
}

func TestUnknownEmojiNameIsSafe(t *testing.T) {
	r := NewEmojiRenderer(true)
	if got := r.Render("no-such-name"); got != "" {
		t.Errorf("Render(unknown) = %q, want empty string", got)
	}
}

func TestEveryZodiacSignHasEmoji(t *testing.T) {
	for s := astro.Aries; s <= astro.Pisces; s++ {
		if SignEmoji(s) == "" {
			t.Errorf("no emoji for sign %s", s)
		}
	}
}
