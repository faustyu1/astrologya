package content

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
)

// SystemPrompt задаёт голос канала и жёсткие рамки.
// Астрономию модель не считает — она приходит готовой в пользовательском
// сообщении, и переписывать её запрещено.
const SystemPrompt = `Ты пишешь ежедневный гороскоп для русскоязычного Telegram-канала.

ГОЛОС
— Обращайся на «ты». Тепло, уверенно, по-человечески.
— Без пафоса вроде «звёзды велят» и без канцелярита.
— Конкретика вместо воды. Плохо: «будьте осторожны в делах».
  Хорошо: «не подписывай ничего до 15:00».

ФАКТЫ
— Положение планет, аспекты и время дано в запросе. Это реальный расчёт.
— Использовать только эти данные. Ничего не выдумывать и не менять.
— Главное событие суток бери из раздела «ТОЧНЫЕ АСПЕКТЫ СЕГОДНЯ» и назови
  его в общем фоне прямым текстом с точным временем.
— Раздел «ФОН» — это настроение дня, а не новость. Событием его не подавай.
— Строку «Луна без курса» переписывай как есть, вместе со словами «вчера» и
  «завтра», если они там стоят. Не переставляй время местами и не выдавай
  этот период за главное событие, если в запросе нет ничего другого.
— В блоке знака упомяни управителя знака, если он участвует в аспектах дня.

ЗАПРЕЩЕНО
— Медицинские диагнозы и советы по лечению.
— Конкретные советы покупать или продавать что-либо.
— Предсказания смерти, болезней и беременности.
  Здоровье и деньги — только на уровне энергии и настроя.

ФОРМАТ
Верни строго JSON без markdown и без пояснений:
{
  "general": "2-3 предложения общего фона дня",
  "color":   "цвет дня одним словом",
  "number":  число дня от 1 до 9,
  "signs":   [...]
}

Массив "signs" — РОВНО 12 строк, строго в этом порядке, без названий знаков
внутри текста и без каких-либо лишних элементов:
1 Овен, 2 Телец, 3 Близнецы, 4 Рак, 5 Лев, 6 Дева,
7 Весы, 8 Скорпион, 9 Стрелец, 10 Козерог, 11 Водолей, 12 Рыбы.

Каждый текст знака — 2-3 предложения, 180-250 символов:
что происходит → конкретный совет → чего избегать или удачное время.

ЖЁСТКИЕ ЛИМИТЫ ДЛИНЫ, ответ сверх них отклоняется:
— каждый текст знака не длиннее 260 символов;
— поле "general" не длиннее 400 символов.`

// vocPromptMin — порог, с которого Луна без курса вообще попадает в промпт.
// Мягче, чем порог события дня в astro: короткое окно модель может
// упомянуть фоном, но новостью суток его делает не она.
const vocPromptMin = 2 * time.Hour

// FormatSnapshot превращает расчёт в текст для промпта.
func FormatSnapshot(s astro.Snapshot) string {
	tz := astro.Moscow.TZ
	var b strings.Builder

	fmt.Fprintf(&b, "Дата: %s\n\n", s.Date.In(tz).Format("02.01.2006"))

	b.WriteString("ПОЛОЖЕНИЕ ТЕЛ:\n")
	for _, p := range s.Bodies {
		fmt.Fprintf(&b, "- %s: %s %.1f°", p.Body, p.Sign, p.Degree)
		if p.Retrograde {
			b.WriteString(", ретроградный")
		}
		b.WriteString("\n")
	}

	exact, background := splitAspects(s.Aspects)

	if len(exact) > 0 {
		b.WriteString("\nТОЧНЫЕ АСПЕКТЫ СЕГОДНЯ (главные события суток):\n")
		for _, a := range exact {
			writeAspect(&b, a, tz)
		}
	}
	if len(background) > 0 {
		b.WriteString("\nФОН (действует весь день, событием не является):\n")
		for _, a := range background {
			writeAspect(&b, a, tz)
		}
	}

	fmt.Fprintf(&b, "\nЛУНА: %s, %s, %d лунный день, освещённость %.0f%%\n",
		s.Moon.Sign, s.Moon.Phase, s.Moon.LunarDay, s.Moon.Illumination*100)

	// Период без курса есть перед каждой сменой знака и обычно переходит
	// через полночь. В промпт он идёт, только если заметно накрывает сами
	// сутки, и с проговоренными «вчера» и «завтра»: иначе модель добросовестно
	// пересказывала завтрашний период как сегодняшнюю новость, а «с 20:36 до
	// 13:18» читатель видел как перепутанное местами время.
	if v := s.Moon.VoidOfCourse; v != nil {
		dayStart := astro.DayStart(s.Date, astro.Moscow)
		dayEnd := astro.DayEnd(dayStart, astro.Moscow)
		if v.Overlap(dayStart, dayEnd) >= vocPromptMin {
			fmt.Fprintf(&b, "Луна без курса %s\n",
				astro.DescribeRange(*v, dayStart, astro.Moscow))
		}
	}

	fmt.Fprintf(&b, "СОЛНЦЕ: восход %s, закат %s\n",
		s.SunRise.In(tz).Format("15:04"), s.SunSet.In(tz).Format("15:04"))

	if len(s.Retrogrades) > 0 {
		names := make([]string, len(s.Retrogrades))
		for i, body := range s.Retrogrades {
			names[i] = body.String()
		}
		fmt.Fprintf(&b, "РЕТРОГРАДНЫЕ: %s\n", strings.Join(names, ", "))
	}
	return b.String()
}

// splitAspects делит аспекты на события суток и постоянный фон, отбрасывая
// то, что не относится ни к тому, ни к другому.
//
// Аспект между дальними планетами держится месяцами: «Нептун секстиль
// Плутон, орбис 0.1°» верен, но новостью дня не является, а модель, увидев
// самый точный орбис в списке, охотно сделает его главным событием. Такие
// аспекты уходят из промпта — кроме случая, когда они становятся точными
// именно сегодня: это как раз редкое и заметное событие.
//
// Внутри каждой группы сортировка от самого точного к самому широкому,
// чтобы главное было сверху.
func splitAspects(as []astro.Aspect) (exact, background []astro.Aspect) {
	for _, a := range as {
		switch {
		case a.Exact != nil:
			exact = append(exact, a)
		case a.A.IsFast() || a.B.IsFast():
			background = append(background, a)
		}
	}

	byOrb := func(x, y astro.Aspect) int {
		switch {
		case x.Orb < y.Orb:
			return -1
		case x.Orb > y.Orb:
			return 1
		default:
			return 0
		}
	}
	slices.SortStableFunc(exact, func(x, y astro.Aspect) int {
		return x.Exact.Compare(*y.Exact)
	})
	slices.SortStableFunc(background, byOrb)
	return exact, background
}

func writeAspect(b *strings.Builder, a astro.Aspect, tz *time.Location) {
	fmt.Fprintf(b, "- %s %s %s, орбис %.1f°", a.A, a.Kind, a.B, a.Orb)
	if a.Applying {
		b.WriteString(", сходящийся")
	}
	if a.Exact != nil {
		fmt.Fprintf(b, ", точный в %s", a.Exact.In(tz).Format("15:04"))
	}
	b.WriteString("\n")
}

// CacheKey привязывает генерацию к содержимому расчёта, а не только к дате:
// пересчёт с изменившимися данными даст новый ключ и новую генерацию.
func CacheKey(kind string, s astro.Snapshot) string {
	sum := sha256.Sum256([]byte(kind + "|v1|" + FormatSnapshot(s)))
	return kind + ":" + hex.EncodeToString(sum[:16])
}
