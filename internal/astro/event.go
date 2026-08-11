package astro

import (
	"fmt"
	"time"
)

// EventKind — тип астрономического события дня.
type EventKind string

const (
	EventFullMoon     EventKind = "full_moon"
	EventNewMoon      EventKind = "new_moon"
	EventIngress      EventKind = "ingress"
	EventAspect       EventKind = "aspect"
	EventVoidOfCourse EventKind = "void_of_course"
	EventFallback     EventKind = "fallback"
)

// SkyEvent — главное астрономическое событие суток. Выбирается
// детерминированно из снапшота и не зависит от LLM: это астрономия,
// которую модель получает как факт.
type SkyEvent struct {
	Kind        EventKind
	Title       string
	Description string
	At          *time.Time
}

// EventOfDay выбирает событие дня по приоритету:
//
//  1. Полнолуние/новолуние — точные оппозиция/соединение Солнце–Луна.
//  2. Луна без курса, если она покрывает заметную часть дня. Период VoC
//     всегда заканчивается ингрессом, поэтому без этого приоритета ингресс
//     съедал бы день, главная особенность которого — отсутствие курса.
//  3. Ингресс Луны в следующий знак, если он выпадает на эти сутки.
//  4. Точный аспект с участием быстрого тела, самый тесный по орбу.
//  5. Фолбэк: положение Луны.
//
// Намеренно без модели: сюда не должны попадать аспекты дальних планет,
// которые держатся месяцами и событием суток не являются.
func EventOfDay(s Snapshot) SkyEvent {
	dayStart := DayStart(s.Date, Moscow)
	dayEnd := DayEnd(dayStart, Moscow)

	if ev, ok := lunarPhaseEvent(s); ok {
		return ev
	}

	if ev, ok := voidOfCourseEvent(s, dayStart, dayEnd); ok {
		return ev
	}

	if ev, ok := ingressEvent(s, dayStart, dayEnd); ok {
		return ev
	}

	if ev, ok := tightestAspectEvent(s); ok {
		return ev
	}

	return fallbackEvent(s)
}

// lunarPhaseEvent ищет точное соединение или оппозицию Солнца и Луны.
func lunarPhaseEvent(s Snapshot) (SkyEvent, bool) {
	for _, a := range s.Aspects {
		if a.Exact == nil {
			continue
		}
		if !isSunMoon(a.A, a.B) {
			continue
		}
		at := *a.Exact
		switch a.Kind {
		case Opposition:
			return SkyEvent{
				Kind:        EventFullMoon,
				Title:       "Полнолуние",
				At:          &at,
				Description: fmt.Sprintf("Полнолуние в %s. Солнце и Луна в точной оппозиции.", at.In(Moscow.TZ).Format("15:04")),
			}, true
		case Conjunction:
			return SkyEvent{
				Kind:        EventNewMoon,
				Title:       "Новолуние",
				At:          &at,
				Description: fmt.Sprintf("Новолуние в %s. Солнце и Луна в точном соединении.", at.In(Moscow.TZ).Format("15:04")),
			}, true
		}
	}
	return SkyEvent{}, false
}

func isSunMoon(a, b Body) bool {
	return (a == Sun && b == Moon) || (a == Moon && b == Sun)
}

// ingressEvent проверяет, входит ли Луна в следующий знак в эти сутки.
func ingressEvent(s Snapshot, dayStart, dayEnd time.Time) (SkyEvent, bool) {
	at := s.Moon.IngressAt
	if at.IsZero() || at.Before(dayStart) || at.After(dayEnd) {
		return SkyEvent{}, false
	}
	return SkyEvent{
		Kind:        EventIngress,
		Title:       fmt.Sprintf("Луна переходит в %s", signAccusative(s.Moon.NextSign)),
		At:          &at,
		Description: fmt.Sprintf("Луна входит в знак %s в %s.", s.Moon.NextSign, at.In(Moscow.TZ).Format("15:04")),
	}, true
}

// tightestAspectEvent выбирает точный аспект с участием быстрого тела с
// самым тесным орбом. Аспекты медленных планет событием суток не считает.
func tightestAspectEvent(s Snapshot) (SkyEvent, bool) {
	var best *Aspect
	for i := range s.Aspects {
		a := &s.Aspects[i]
		if a.Exact == nil {
			continue
		}
		if !(a.A.IsFast() || a.B.IsFast()) {
			continue
		}
		if best == nil || a.Orb < best.Orb {
			best = a
		}
	}
	if best == nil {
		return SkyEvent{}, false
	}

	at := *best.Exact
	title := fmt.Sprintf("%s %s %s", best.A, best.Kind, best.B)
	desc := fmt.Sprintf("%s %s %s становится точным в %s (орбис %.1f°).",
		best.A, best.Kind, best.B, at.In(Moscow.TZ).Format("15:04"), best.Orb)
	return SkyEvent{Kind: EventAspect, Title: title, Description: desc, At: &at}, true
}

// vocMinToday — сколько времени «без курса» должно прийтись на сами сутки,
// чтобы это стало событием дня.
//
// Период без курса есть перед каждой сменой знака, поэтому мерить его полную
// длину бессмысленно: с порогом в два часа Луна без курса оказывалась
// событием двенадцати дней из четырнадцати, в том числе когда весь период
// приходился на завтра. Считаем только пересечение с сутками и просим
// половину рабочего дня.
const vocMinToday = 6 * time.Hour

// voidOfCourseEvent описывает Луну без курса, если она занимает заметную
// часть именно этих суток.
func voidOfCourseEvent(s Snapshot, dayStart, dayEnd time.Time) (SkyEvent, bool) {
	v := s.Moon.VoidOfCourse
	if v == nil || v.Overlap(dayStart, dayEnd) < vocMinToday {
		return SkyEvent{}, false
	}
	return SkyEvent{
		Kind:        EventVoidOfCourse,
		Title:       "Луна без курса",
		Description: "Луна без курса " + DescribeRange(*v, dayStart, Moscow) + ".",
		At:          &v.From,
	}, true
}

func fallbackEvent(s Snapshot) SkyEvent {
	desc := fmt.Sprintf("Луна в знаке %s, %d лунный день.",
		s.Moon.Sign, s.Moon.LunarDay)
	return SkyEvent{
		Kind:        EventFallback,
		Title:       fmt.Sprintf("Луна в %s", signPrepositional(s.Moon.Sign)),
		Description: desc,
	}
}

// Падежи знаков: «в Стрельце» (предложный) и «переходит в Стрельца» (винительный).
var signPrepositionalCase = map[Sign]string{
	Aries: "Овне", Taurus: "Тельце", Gemini: "Близнецах", Cancer: "Раке",
	Leo: "Льве", Virgo: "Деве", Libra: "Весах", Scorpio: "Скорпионе",
	Sagittarius: "Стрельце", Capricorn: "Козероге", Aquarius: "Водолее", Pisces: "Рыбах",
}

var signAccusativeCase = map[Sign]string{
	Aries: "Овна", Taurus: "Тельца", Gemini: "Близнецов", Cancer: "Рака",
	Leo: "Льва", Virgo: "Деву", Libra: "Весы", Scorpio: "Скорпиона",
	Sagittarius: "Стрельца", Capricorn: "Козерога", Aquarius: "Водолея", Pisces: "Рыб",
}

func signPrepositional(s Sign) string {
	if v, ok := signPrepositionalCase[s]; ok {
		return v
	}
	return s.String()
}

func signAccusative(s Sign) string {
	if v, ok := signAccusativeCase[s]; ok {
		return v
	}
	return s.String()
}
