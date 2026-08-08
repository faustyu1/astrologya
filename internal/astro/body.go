package astro

import "math"

type Body int

const (
	Sun Body = iota
	Moon
	Mercury
	Venus
	Mars
	Jupiter
	Saturn
	Uranus
	Neptune
	Pluto
	Chiron
	Lilith
	NorthNode
)

// AllBodies — порядок важен: он определяет порядок перечисления в промпте.
var AllBodies = []Body{
	Sun, Moon, Mercury, Venus, Mars, Jupiter, Saturn,
	Uranus, Neptune, Pluto, Chiron, Lilith, NorthNode,
}

var bodyNames = [...]string{
	"Солнце", "Луна", "Меркурий", "Венера", "Марс", "Юпитер", "Сатурн",
	"Уран", "Нептун", "Плутон", "Хирон", "Лилит", "Северный узел",
}

func (b Body) String() string {
	if int(b) < 0 || int(b) >= len(bodyNames) {
		return "неизвестное тело"
	}
	return bodyNames[b]
}

// IsFast отмечает светила и личные планеты — те, что заметно смещаются за
// сутки. Их аспекты и составляют событие дня. Аспекты между дальними
// телами держатся неделями и месяцами, поэтому новостью суток не являются.
func (b Body) IsFast() bool {
	switch b {
	case Sun, Moon, Mercury, Venus, Mars:
		return true
	}
	return false
}

type Sign int

const (
	Aries Sign = iota
	Taurus
	Gemini
	Cancer
	Leo
	Virgo
	Libra
	Scorpio
	Sagittarius
	Capricorn
	Aquarius
	Pisces
)

var signNames = [...]string{
	"Овен", "Телец", "Близнецы", "Рак", "Лев", "Дева",
	"Весы", "Скорпион", "Стрелец", "Козерог", "Водолей", "Рыбы",
}

func (s Sign) String() string {
	if int(s) < 0 || int(s) >= len(signNames) {
		return "неизвестный знак"
	}
	return signNames[s]
}

// Norm360 приводит угол в диапазон [0, 360).
func Norm360(x float64) float64 {
	r := math.Mod(x, 360)
	if r < 0 {
		r += 360
	}
	return r
}

func SignOf(lon float64) Sign {
	return Sign(int(Norm360(lon)/30) % 12)
}

func DegreeInSign(lon float64) float64 {
	return math.Mod(Norm360(lon), 30)
}
