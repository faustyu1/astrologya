package astro

import (
	"testing"
	"time"
)

func msk(day, hour, min int) time.Time {
	return time.Date(2026, 8, day, hour, min, 0, 0, Moscow.TZ)
}

// Сутки считаются от местной полуночи. Truncate(24h) резал по UTC и сдвигал
// расчёт на три часа, а дату из PREVIEW_DATE — на сутки назад.
func TestDayStartIsLocalMidnight(t *testing.T) {
	for _, at := range []time.Time{msk(16, 0, 0), msk(16, 3, 0), msk(16, 12, 0), msk(16, 23, 59)} {
		got := DayStart(at, Moscow)
		if want := msk(16, 0, 0); !got.Equal(want) {
			t.Errorf("DayStart(%s) = %s, want %s",
				at.Format("02.01 15:04"), got.Format("02.01 15:04"), want.Format("02.01 15:04"))
		}
	}
	if got, want := DayEnd(msk(16, 0, 0), Moscow), msk(17, 0, 0); !got.Equal(want) {
		t.Errorf("DayEnd = %s, want %s", got, want)
	}
}

func TestTimeRangeOverlap(t *testing.T) {
	dayStart, dayEnd := msk(14, 0, 0), msk(15, 0, 0)

	for name, tc := range map[string]struct {
		r    TimeRange
		want time.Duration
	}{
		"весь день":      {TimeRange{msk(13, 22, 23), msk(15, 17, 19)}, 24 * time.Hour},
		"хвост со вчера": {TimeRange{msk(13, 20, 0), msk(14, 6, 0)}, 6 * time.Hour},
		"начало сегодня": {TimeRange{msk(14, 20, 0), msk(15, 11, 0)}, 4 * time.Hour},
		"целиком завтра": {TimeRange{msk(15, 5, 0), msk(15, 11, 0)}, 0},
		"целиком вчера":  {TimeRange{msk(13, 5, 0), msk(13, 11, 0)}, 0},
		"внутри суток":   {TimeRange{msk(14, 10, 30), msk(14, 12, 30)}, 2 * time.Hour},
	} {
		if got := tc.r.Overlap(dayStart, dayEnd); got != tc.want {
			t.Errorf("%s: overlap = %v, want %v", name, got, tc.want)
		}
	}
}

// Промежуток почти всегда переходит через полночь: без слов «вчера» и
// «завтра» «с 20:36 до 13:18» читается как перепутанное местами время.
func TestDescribeRangeNamesTheDay(t *testing.T) {
	dayStart := msk(14, 0, 0)

	for name, tc := range map[string]struct {
		r    TimeRange
		want string
	}{
		"внутри суток":   {TimeRange{msk(14, 10, 30), msk(14, 12, 30)}, "с 10:30 до 12:30"},
		"началось вчера": {TimeRange{msk(13, 22, 23), msk(14, 11, 38)}, "до 11:38 (началась вчера в 22:23)"},
		"кончится завтра": {TimeRange{msk(14, 20, 36), msk(15, 13, 18)},
			"с 20:36 и до 13:18 следующего дня"},
		"весь день": {TimeRange{msk(13, 22, 23), msk(15, 17, 19)},
			"весь день — с 22:23 вчера и до 17:19 завтра"},
	} {
		if got := DescribeRange(tc.r, dayStart, Moscow); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
