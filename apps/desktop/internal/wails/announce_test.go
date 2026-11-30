package wailsui

import (
	"os"
	"path/filepath"
	"testing"

	clientapp "uniclog.io/sonoryx/internal/clientcore"
	"uniclog.io/sonoryx/internal/soundprefs"
)

func TestAnnouncementsPersistAndFollowInterfaceLanguage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Sonoryx", "settings.json")
	first := NewService(clientapp.New(clientapp.Options{}))
	if err := first.enableSettings(path); err != nil {
		t.Fatal(err)
	}
	if got := first.Snapshot().Announcements; !got.Join || !got.Leave || !got.Away || !got.Returned || got.Volume != 0.5 || got.Language != "" {
		t.Fatalf("defaults = %+v", got)
	}
	if err := first.SetAnnouncements(AnnouncementsDTO{Join: true, Leave: false, Away: true, Returned: false, Volume: 0.4, Voice: "male"}); err != nil {
		t.Fatal(err)
	}
	if err := first.SetLocale("en"); err != nil {
		t.Fatal(err)
	}
	if got := first.client.Announcements().Language; got != "en" {
		t.Fatalf("automatic language did not follow the interface: %q", got)
	}

	second := NewService(clientapp.New(clientapp.Options{}))
	if err := second.enableSettings(path); err != nil {
		t.Fatal(err)
	}
	want := soundprefs.Announcements{Join: true, Away: true, Volume: 0.4, Voice: "male", Language: "en"}
	if got := second.client.Announcements(); got != want {
		t.Fatalf("restored = %+v, want %+v", got, want)
	}
	if got := second.Snapshot().Announcements; got.Language != "" || got.Leave || got.Returned {
		t.Fatalf("restored view = %+v", got)
	}

	if err := second.SetAnnouncements(AnnouncementsDTO{Join: true, Volume: 0.4, Voice: "male", Language: "ky"}); err != nil {
		t.Fatal(err)
	}
	if err := second.SetLocale("ru"); err != nil {
		t.Fatal(err)
	}
	if got := second.client.Announcements().Language; got != "ky" {
		t.Fatalf("an explicit language changed with the interface: %q", got)
	}
}

func TestSavedAnnouncementsWithoutAwayFieldsKeepThemOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"vadMode":"hybrid","vadSensitivity":0.5,"announcements":{"join":false,"leave":true,"volume":2,"voice":"robot","language":"de"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewService(clientapp.New(clientapp.Options{}))
	if err := s.enableSettings(path); err != nil {
		t.Fatal(err)
	}
	want := soundprefs.Announcements{Leave: true, Away: true, Returned: true, Volume: 0.5, Voice: "female", Language: "ru"}
	if got := s.client.Announcements(); got != want {
		t.Fatalf("restored = %+v, want %+v", got, want)
	}
}

func TestSetAnnouncementsRejectsUnknownLanguage(t *testing.T) {
	s := NewService(clientapp.New(clientapp.Options{}))
	if err := s.SetAnnouncements(AnnouncementsDTO{Volume: 0.5, Voice: "female", Language: "de"}); err == nil {
		t.Fatal("unknown language accepted")
	}
	if err := s.SetAnnouncements(AnnouncementsDTO{Volume: 3, Voice: "female"}); err == nil {
		t.Fatal("out-of-range volume accepted")
	}
}

func TestSpokenLanguage(t *testing.T) {
	for _, c := range []struct{ choice, locale, want string }{
		{"", "en", "en"}, {"", "ky", "ky"}, {"", "de", "ru"}, {"", "", "ru"}, {"ky", "en", "ky"},
	} {
		if got := spokenLanguage(c.choice, c.locale); got != c.want {
			t.Fatalf("spokenLanguage(%q, %q) = %q, want %q", c.choice, c.locale, got, c.want)
		}
	}
}
