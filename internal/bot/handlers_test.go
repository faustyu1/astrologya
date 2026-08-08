package bot

import (
	"strings"
	"testing"
)

func TestStartMessageMentionsChannel(t *testing.T) {
	got := StartMessage("@astrologyanescam")

	if !strings.Contains(got, "@astrologyanescam") {
		t.Errorf("start message must name the channel:\n%s", got)
	}
	// Обещание «на реальных данных» — единственное, что отличает канал от
	// сотни других, поэтому в приветствии оно должно быть.
	if !strings.Contains(got, "реальным положениям планет") {
		t.Errorf("start message must state that the data is computed:\n%s", got)
	}
	if n := len([]rune(got)); n > 1024 {
		t.Errorf("start message is %d runes; keep it short", n)
	}
}

func TestResolveChatID(t *testing.T) {
	channel, err := ResolveChatID("@astrologyanescam")
	if err != nil {
		t.Fatalf("channel: %v", err)
	}
	if channel.Username != "@astrologyanescam" || channel.ID != 0 {
		t.Errorf("channel resolved to %#v", channel)
	}

	private, err := ResolveChatID("1415937101")
	if err != nil {
		t.Fatalf("private chat: %v", err)
	}
	if private.ID != 1415937101 || private.Username != "" {
		t.Errorf("private chat resolved to %#v", private)
	}

	if _, err := ResolveChatID("не-айди"); err == nil {
		t.Error("expected an error for a value that is neither @username nor a number")
	}
}
