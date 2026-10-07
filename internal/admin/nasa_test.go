package admin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/faustyu/astrologya/internal/external"
)

type fakeAPOD struct {
	apod *external.APOD
	err  error
	day  time.Time
}

func (f *fakeAPOD) ForDate(_ context.Context, day time.Time) (*external.APOD, error) {
	f.day = day
	return f.apod, f.err
}

type fakePhotos struct {
	caption, url string
	err          error
}

func (f *fakePhotos) SendPhoto(_ context.Context, _, caption, url string) (int, error) {
	f.caption, f.url = caption, url
	return 1, f.err
}

func TestNasaSendsTodaysPicture(t *testing.T) {
	src := &fakeAPOD{apod: &external.APOD{Date: "2026-08-09", Title: "Галактика",
		URL: "https://example.org/a.jpg", MediaType: "image"}}
	photos := &fakePhotos{}
	sender := &fakeSender{}
	a := newAdmin(t, &fakeRepo{}, &fakePosts{}, sender).WithAPOD(src, photos)

	if !a.Handle(context.Background(), adminID, adminID, "/nasa") {
		t.Fatal("/nasa not handled")
	}
	if got := src.day.Format("2006-01-02"); got != "2026-08-09" {
		t.Errorf("asked for %s, want today", got)
	}
	if photos.url != "https://example.org/a.jpg" || !strings.Contains(photos.caption, "Галактика") {
		t.Errorf("photo = %q / %q", photos.url, photos.caption)
	}
	if len(sender.messages) != 0 {
		t.Errorf("unexpected text replies: %v", sender.messages)
	}
}

func TestNasaReportsTheError(t *testing.T) {
	src := &fakeAPOD{err: errors.New("apod: status 404")}
	sender := &fakeSender{}
	a := newAdmin(t, &fakeRepo{}, &fakePosts{}, sender).WithAPOD(src, &fakePhotos{})

	a.Handle(context.Background(), adminID, adminID, "/nasa")

	if len(sender.messages) != 1 || !strings.Contains(sender.messages[0].text, "status 404") {
		t.Errorf("replies = %v", sender.messages)
	}
}

func TestNasaIsHiddenFromStrangers(t *testing.T) {
	photos := &fakePhotos{}
	a := newAdmin(t, &fakeRepo{}, &fakePosts{}, &fakeSender{}).
		WithAPOD(&fakeAPOD{apod: &external.APOD{URL: "x", MediaType: "image"}}, photos)

	if a.Handle(context.Background(), 999, 999, "/nasa") {
		t.Fatal("a stranger's /nasa was handled")
	}
	if photos.url != "" {
		t.Error("stranger got the picture")
	}
}
