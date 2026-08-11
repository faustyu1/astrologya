package astro

import (
	"fmt"
	"time"
)

// Overlap — сколько времени промежуток занимает внутри [from, to).
func (r TimeRange) Overlap(from, to time.Time) time.Duration {
	lo, hi := r.From, r.To
	if lo.Before(from) {
		lo = from
	}
	if hi.After(to) {
		hi = to
	}
	if !hi.After(lo) {
		return 0
	}
	return hi.Sub(lo)
}

// DescribeRange описывает промежуток относительно суток dayStart словами,
// понятными читателю поста.
//
// Голое «с 20:36 до 13:18» читается как ошибка: промежуток почти всегда
// переходит через полночь, и без привязки к дню кажется, что время
// перепутано местами. Поэтому вчерашнее начало и завтрашний конец
// проговариваются, а промежуток, накрывший сутки целиком, так и называется.
func DescribeRange(r TimeRange, dayStart time.Time, loc Location) string {
	dayEnd := DayEnd(dayStart, loc)
	from, to := r.From.In(loc.TZ), r.To.In(loc.TZ)

	startedEarlier := from.Before(dayStart)
	endsLater := !to.Before(dayEnd)

	switch {
	case startedEarlier && endsLater:
		return fmt.Sprintf("весь день — с %s вчера и до %s завтра",
			from.Format("15:04"), to.Format("15:04"))
	case startedEarlier:
		return fmt.Sprintf("до %s (началась вчера в %s)",
			to.Format("15:04"), from.Format("15:04"))
	case endsLater:
		return fmt.Sprintf("с %s и до %s следующего дня",
			from.Format("15:04"), to.Format("15:04"))
	default:
		return fmt.Sprintf("с %s до %s", from.Format("15:04"), to.Format("15:04"))
	}
}
