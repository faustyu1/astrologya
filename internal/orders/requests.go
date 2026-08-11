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
				"Четыре блока: «Главное на неделе» — один транзит с датой и тем, "+
				"как он ощущается; «Что это даёт» — куда направить силы; "+
				"«Где притормозить» — что не стоит начинать и почему; "+
				"«Дни недели» — по датам, где сильные, где спокойные. "+
				"Каждый блок начинай с сути, а не с пересказа задания.",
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
				"Шесть блоков: «Фон месяца» — одна главная тема; «Ключевые даты» — "+
				"3-5 дат с тем, что в них происходит; «Работа и дела»; "+
				"«Отношения»; «Ресурс и режим» — когда энергии больше, когда меньше; "+
				"«На что опереться» — сильная сторона карты, которая в этом месяце работает. "+
				"Даты называй числами, без «в середине месяца».",
			from.In(tz).Format("02.01.2006"), to.In(tz).Format("02.01.2006")),
		Facts: facts,
		Note:  noteFor(n),
	}
}

// GoodDaysRequest — календарь удачных дат на месяц. Считается на тех же
// транзитах, что и прогноз: разница в задании, а не в астрономии.
func GoodDaysRequest(b content.BirthFacts, n astro.NatalChart, transits []astro.Aspect,
	from, to time.Time, tz *time.Location,
) content.AnalysisRequest {
	facts := content.FormatBirth(b) + content.FormatNatal(n) + content.FormatTransits(transits, tz)
	return content.AnalysisRequest{
		Kind:  GoodDays,
		Title: "Удачные даты",
		Task: fmt.Sprintf(
			"Разложи период с %s по %s на даты по транзитам к натальной карте. "+
				"Пять блоков: «Лучшие дни» — 3-5 дат с тем, для чего именно они хороши; "+
				"«Дни для разговоров и подписей» — когда договариваться; "+
				"«Дни для старта» — когда начинать новое; "+
				"«Дни поберечься» — когда лучше не давить и не подписывать, с причиной; "+
				"«Если выбирать один день» — одна дата и почему она. "+
				"Каждая дата — числом. Не выдумывай дат вне периода и не оценивай "+
				"дни, для которых в расчёте ничего нет.",
			from.In(tz).Format("02.01.2006"), to.In(tz).Format("02.01.2006")),
		Facts: facts,
		Note:  noteFor(n),
	}
}

// ForecastYearRequest — годовой прогноз крупными мазками.
func ForecastYearRequest(b content.BirthFacts, n astro.NatalChart, transits []astro.Aspect,
	from, to time.Time, tz *time.Location,
) content.AnalysisRequest {
	facts := content.FormatBirth(b) + content.FormatNatal(n) + content.FormatTransits(transits, tz)
	return content.AnalysisRequest{
		Kind:  ForecastYear,
		Title: "Год впереди",
		Task: fmt.Sprintf(
			"Сделай прогноз на год с %s по %s по транзитам медленных планет к натальной карте. "+
				"Семь блоков: «Тема года» — одна главная линия; «Периоды подъёма» — "+
				"месяцы с датами, когда идёт легче; «Проверки на прочность» — "+
				"напряжённые транзиты с датами и тем, что они на самом деле требуют; "+
				"«Работа и деньги»; «Отношения»; «Точки поворота» — 2-3 конкретные даты, "+
				"вокруг которых меняется картина; «Как пройти этот год» — краткий вывод. "+
				"Опирайся на долгие транзиты, а не на дневные мелочи: год складывается из них.",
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
			"Четыре блока: «Коротко» — прямой ответ в двух-трёх предложениях, " +
			"без разгона; «Что в карте» — врождённая часть ответа; " +
			"«Что сейчас» — транзиты с датами, которые на это влияют; " +
			"«Что делать» — конкретный шаг и срок. " +
			"Отвечай на заданный вопрос, а не на соседний, и не уходи в общий разбор личности.",
		Facts: facts,
		Note:  noteFor(n),
	}
}

// NatalRequest — полный разбор карты рождения.
func NatalRequest(b content.BirthFacts, n astro.NatalChart) content.AnalysisRequest {
	return content.AnalysisRequest{
		Kind:  Natal,
		Title: "Натальная карта",
		Task: "Разбери натальную карту. Шесть-семь блоков: «Стержень» — Солнце и то, " +
			"на чём человек держится; «Опоры» — Луна, что даёт покой и что выбивает; " +
			"«Как думает и говорит» — Меркурий; «Что любит и как добивается» — Венера и Марс; " +
			"«Сильные стороны» — по гармоничным аспектам, с примерами из жизни; " +
			"«Точки роста» — по напряжённым аспектам, честно, но без приговоров; " +
			"«Как этим пользоваться» — три конкретных вывода. " +
			"Пиши про этого человека, а не про знак вообще. " +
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
			"Пять блоков: «Что притягивает» — аспекты, которые держат вместе; " +
			"«Где легко» — в чём вы понимаете друг друга без слов; " +
			"«Где искрит» — напряжённые аспекты и как они проявляются в быту; " +
			"«О чём договориться» — два-три конкретных соглашения; " +
			"«Что даёт опору» — на чём пара выезжает в трудный момент. " +
			"Пиши о паре, а не о каждом по отдельности, и не назначай виноватого.",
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
				"Три блока: «Главное сегодня» — с точным временем; "+
				"«На что опереться» — одно действие, которое сегодня даётся легче обычного; "+
				"«Что отложить» — одно конкретное дело и до какого часа. "+
				"Коротко и по делу: это утреннее сообщение, а не разбор.",
			local.Format("02.01.2006")),
		Facts: facts,
		Note:  noteFor(n),
	}
}
