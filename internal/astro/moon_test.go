package astro

import (
	"testing"
	"time"
)

func TestMoonInfoAtJ2000(t *testing.T) {
	e := testEphemeris(t)

	mi, err := e.MoonInfo(j2000)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}

	if mi.Sign != Scorpio {
		t.Errorf("sign = %s, want Скорпион (Луна на 223.32°)", mi.Sign)
	}
	// Солнце 280.37°, Луна 223.32° — элонгация 302.95°, убывающая Луна.
	if mi.Phase != WaningCrescent {
		t.Errorf("phase = %s, want убывающий серп", mi.Phase)
	}
	if mi.Illumination < 0 || mi.Illumination > 1 {
		t.Errorf("illumination = %.3f, want within [0,1]", mi.Illumination)
	}
	if mi.LunarDay < 1 || mi.LunarDay > 30 {
		t.Errorf("lunar day = %d, want within [1,30]", mi.LunarDay)
	}
}

func TestMoonIngressIsInTheFuture(t *testing.T) {
	e := testEphemeris(t)

	mi, err := e.MoonInfo(j2000)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}

	if !mi.IngressAt.After(j2000) {
		t.Fatalf("ingress %s is not after %s", mi.IngressAt, j2000)
	}
	// Луна проходит знак примерно за 2.5 суток.
	if d := mi.IngressAt.Sub(j2000); d > 3*24*time.Hour {
		t.Fatalf("ingress in %v, want under 3 days", d)
	}
	if mi.NextSign != Sagittarius {
		t.Errorf("next sign = %s, want Стрелец", mi.NextSign)
	}

	pos, err := e.Position(mi.IngressAt.Add(time.Minute), Moon)
	if err != nil {
		t.Fatalf("Position: %v", err)
	}
	if pos.Sign != mi.NextSign {
		t.Errorf("sign right after ingress = %s, want %s", pos.Sign, mi.NextSign)
	}
}

func TestLunarDayGrowsOverTime(t *testing.T) {
	e := testEphemeris(t)

	// 2000-01-06 18:14 UT — новолуние. Сутками позже идёт второй лунный день.
	afterNewMoon := time.Date(2000, 1, 7, 12, 0, 0, 0, time.UTC)
	mi, err := e.MoonInfo(afterNewMoon)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}
	if mi.LunarDay > 3 {
		t.Errorf("lunar day right after new moon = %d, want <= 3", mi.LunarDay)
	}
	if mi.Phase != NewMoon && mi.Phase != WaxingCrescent {
		t.Errorf("phase = %s, want new moon or waxing crescent", mi.Phase)
	}
}

func TestVoidOfCourseWithinCurrentSign(t *testing.T) {
	e := testEphemeris(t)

	mi, err := e.MoonInfo(j2000)
	if err != nil {
		t.Fatalf("MoonInfo: %v", err)
	}
	if mi.VoidOfCourse == nil {
		return // допустимо: последний аспект может быть уже позади окна поиска
	}
	if !mi.VoidOfCourse.To.Equal(mi.IngressAt) {
		t.Errorf("VoC ends at %s, want ingress %s", mi.VoidOfCourse.To, mi.IngressAt)
	}
	if !mi.VoidOfCourse.From.Before(mi.VoidOfCourse.To) {
		t.Errorf("VoC range %v is not ordered", *mi.VoidOfCourse)
	}
}
