package orders

import (
	"fmt"
	"time"

	"github.com/faustyu/astrologya/internal/astro"
	"github.com/faustyu/astrologya/internal/content"
)

// noteFor возвращает честную оговорку для карты без точного времени.
func noteFor(n astro.NatalChart) string {
	if n.TimeUnknown {
		return content.TimeUnknownNote
	}
	return ""
}

// TransitWeekRequest — бесплатный крючок: что происходит с картой семь дней.
func TransitWeekRequest(b content.BirthFacts, n astro.NatalChart, transits []astro.Aspect,
	from, to time.Time, tz *time.Location,
) content.AnalysisRequest {
	facts := content.FormatBirth(b) + content.FormatNatal(n) + content.FormatTransits(transits, tz)
	return content.AnalysisRequest{
		Kind:  TransitWeek,
		Title: "Транзиты на неделю",
		Task: fmt.Sprintf(
			"Разбери транзиты к натальной карте на период с %s по %s. "+
				"Сделай 3-5 блоков: главный транзит недели с датой, "+
				"на что он влияет, что делать и чего не делать, "+
				"и один блок «удачные дни» с конкретными датами.",
			from.In(tz).Format("02.01.2006"), to.In(tz).Format("02.01.2006")),
		Facts: facts,
		Note:  noteFor(n),
	}
}

// ForecastMonthRequest — прогноз на месяц по транзитам.
func ForecastMonthRequest(b content.BirthFacts, n astro.NatalChart, transits []astro.Aspect,
	from, to time.Time, tz *time.Location,
) content.AnalysisRequest {
	facts := content.FormatBirth(b) + content.FormatNatal(n) + content.FormatTransits(transits, tz)
	return content.AnalysisRequest{
		Kind:  ForecastMonth,
		Title: "Прогноз на месяц",
		Task: fmt.Sprintf(
			"Сделай прогноз на период с %s по %s по транзитам к натальной карте. "+
				"5-7 блоков: общий фон месяца, ключевые даты, работа и дела, "+
				"отношения и общение, энергия и режим, на что опереться.",
			from.In(tz).Format("02.01.2006"), to.In(tz).Format("02.01.2006")),
		Facts: facts,
		Note:  noteFor(n),
	}
}

// QuestionRequest — разовый вопрос по карте.
func QuestionRequest(b content.BirthFacts, n astro.NatalChart, transits []astro.Aspect,
	question string, tz *time.Location,
) content.AnalysisRequest {
	facts := content.FormatBirth(b) + content.FormatNatal(n) + content.FormatTransits(transits, tz) +
		"\nВОПРОС ЧЕЛОВЕКА: " + question + "\n"
	return content.AnalysisRequest{
		Kind:  Question,
		Title: "Ответ на твой вопрос",
		Task: "Ответь на вопрос человека, опираясь на его карту и текущие транзиты. " +
			"3-5 блоков: что говорит карта, что говорят транзиты сейчас, " +
			"конкретный совет и сроки. Не уходи от вопроса.",
		Facts: facts,
		Note:  noteFor(n),
	}
}

// NatalRequest — полный разбор карты рождения.
func NatalRequest(b content.BirthFacts, n astro.NatalChart) content.AnalysisRequest {
	return content.AnalysisRequest{
		Kind:  Natal,
		Title: "Натальная карта",
		Task: "Разбери натальную карту. 5-7 блоков: Солнце и стержень характера, " +
			"Луна и эмоциональные опоры, Меркурий и способ думать, " +
			"Венера и Марс, сильные стороны по аспектам, точки роста. " +
			"Если дома рассчитаны — упомяни их, если нет — не упоминай.",
		Facts: content.FormatBirth(b) + content.FormatNatal(n),
		Note:  noteFor(n),
	}
}

// SynastryRequest — совместимость двух карт.
func SynastryRequest(first, second content.BirthFacts, a, b astro.NatalChart,
	aspects []astro.Aspect,
) content.AnalysisRequest {
	facts := "ПЕРВЫЙ ЧЕЛОВЕК\n" + content.FormatBirth(first) + content.FormatNatal(a) +
		"\nВТОРОЙ ЧЕЛОВЕК\n" + content.FormatBirth(second) + content.FormatNatal(b) +
		content.FormatSynastry(aspects)

	note := ""
	if a.TimeUnknown || b.TimeUnknown {
		note = content.TimeUnknownNote
	}

	return content.AnalysisRequest{
		Kind:  Synastry,
		Title: "Совместимость",
		Task: "Разбери совместимость двух карт по аспектам между ними. " +
			"4-6 блоков: как вы притягиваетесь, где легко, где искрит, " +
			"о чём договариваться, что даёт паре опору. " +
			"Пиши о паре, а не о каждом по отдельности.",
		Facts: facts,
		Note:  note,
	}
}

// DailyPersonalRequest — утренний прогноз подписчика на конкретные сутки.
func DailyPersonalRequest(b content.BirthFacts, n astro.NatalChart,
	transits []astro.Aspect, day time.Time, tz *time.Location,
) content.AnalysisRequest {
	local := day.In(tz)
	facts := content.FormatBirth(b) + content.FormatNatal(n) + content.FormatTransits(transits, tz)

	return content.AnalysisRequest{
		Kind:  SubDaily,
		Title: "Твой день · " + local.Format("02.01.2006"),
		Task: fmt.Sprintf(
			"Напиши личный прогноз на %s по транзитам к натальной карте. "+
				"3-4 блока: главное сегодня с точным временем, на что опереться, "+
				"чего не делать. Коротко и по делу, без общих слов.",
			local.Format("02.01.2006")),
		Facts: facts,
		Note:  noteFor(n),
	}
}
