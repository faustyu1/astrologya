package render

import (
	"fmt"
	"sync/atomic"

	"github.com/faustyu/astrologya/internal/astro"
)

// Emoji связывает premium-эмодзи с обычным аналогом.
// Fallback используется, когда premium недоступен, и одновременно служит
// содержимым тега <tg-emoji> — Telegram показывает его старым клиентам.
type Emoji struct {
	ID       string
	Fallback string
}

// Emojis — ID выданы владельцем канала. Астрологических премиум-эмодзи
// в наборе нет, поэтому знаки зодиака и планеты идут обычными символами.
var Emojis = map[string]Emoji{
	"calendar":  {"5890937706803894250", "📅"},
	"clock":     {"5983150113483134607", "⏰"},
	"time_gone": {"5775896410780079073", "🕓"},
	"chart_up":  {"5870930636742595124", "📈"},
	"stats":     {"5870921681735781843", "📊"},
	"info":      {"6028435952299413210", "ℹ️"},
	"megaphone": {"6039422865189638057", "📣"},
	"bell":      {"6039486778597970865", "🔔"},
	"gift":      {"6032644646587338669", "🎁"},
	"celebrate": {"6041731551845159060", "🎉"},
	"check":     {"5870633910337015697", "✅"},
	"cross":     {"5870657884844462243", "❌"},
	"link":      {"5769289093221454192", "🔗"},
	"pin":       {"6042011682497106307", "📍"},
	"eye":       {"6037397706505195857", "👁"},
	"smile":     {"5870764288364252592", "🙂"},
	"write":     {"5870753782874246579", "✍️"},
	"media":     {"6035128606563241721", "🖼"},
	"bot":       {"6030400221232501136", "🤖"},
	"settings":  {"5870982283724328568", "⚙️"},
	"profile":   {"5870994129244131212", "👤"},
	"people":    {"5870772616305839506", "👥"},
	"coin":      {"5904462880941545555", "🪙"},
	"wallet":    {"5769126056262898415", "👛"},
	"down":      {"5893057118545646106", "🔽"},
}

// signEmoji — стандартные символы зодиака, premium-аналогов не выдано.
var signEmoji = [...]string{
	"♈", "♉", "♊", "♋", "♌", "♍", "♎", "♏", "♐", "♑", "♒", "♓",
}

func SignEmoji(s astro.Sign) string {
	if int(s) < 0 || int(s) >= len(signEmoji) {
		return ""
	}
	return signEmoji[s]
}

// EmojiRenderer печатает premium-эмодзи, пока Telegram их принимает.
// Ботам без купленного на Fragment юзернейма custom emoji запрещены,
// поэтому при первой же ошибке отправки вызывается Disable.
type EmojiRenderer struct {
	premium atomic.Bool
}

func NewEmojiRenderer(premium bool) *EmojiRenderer {
	r := &EmojiRenderer{}
	r.premium.Store(premium)
	return r
}

func (r *EmojiRenderer) Enabled() bool { return r.premium.Load() }
func (r *EmojiRenderer) Disable()      { r.premium.Store(false) }

func (r *EmojiRenderer) Render(name string) string {
	e, ok := Emojis[name]
	if !ok {
		return ""
	}
	if !r.premium.Load() {
		return e.Fallback
	}
	return fmt.Sprintf(`<tg-emoji emoji-id="%s">%s</tg-emoji>`, e.ID, e.Fallback)
}
