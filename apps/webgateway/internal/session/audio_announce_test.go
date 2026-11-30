package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"uniclog.io/sonoryx/internal/clientcore"
	"uniclog.io/sonoryx/internal/soundprefs"
)

func announceTestSession(t *testing.T, path string) *Session {
	t.Helper()
	return &Session{Core: clientcore.New(clientcore.Options{}), ctx: context.Background(), audioPath: path}
}

func TestAnnouncementSettingsDefaultsAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web.settings.json")
	first := announceTestSession(t, path)
	got := first.AudioSettings()
	if !got.AnnounceJoin || !got.AnnounceLeave || !got.AnnounceAway || !got.AnnounceReturned || got.AnnounceVolume != 0.5 {
		t.Fatalf("defaults = %+v", got)
	}
	if !got.CueJoin || !got.CueLeave || got.AnnounceVoice != "female" || got.AnnounceLanguage != "ru" {
		t.Fatalf("defaults = %+v", got)
	}
	off, volume := false, float32(0.3)
	changes := []AudioChange{
		{Name: "announceAway", Enabled: &off},
		{Name: "announceReturned", Enabled: &off},
		{Name: "announceVolume", Number: &volume},
		{Name: "announceVoice", Choice: "male"},
		{Name: "announceLanguage", Choice: "ky"},
		{Name: "cueLeave", Enabled: &off},
	}
	for _, change := range changes {
		if err := first.UpdateAudio(change); err != nil {
			t.Fatalf("%s: %v", change.Name, err)
		}
	}

	second := announceTestSession(t, path)
	second.loadAudioProfile()
	got = second.AudioSettings()
	if got.AnnounceAway || got.AnnounceReturned || !got.AnnounceJoin || got.AnnounceVolume != 0.3 ||
		got.AnnounceVoice != "male" || got.AnnounceLanguage != "ky" || got.CueLeave || !got.CueJoin {
		t.Fatalf("restored = %+v", got)
	}
}

func TestAnnouncementSettingsRejectInvalidValues(t *testing.T) {
	s := announceTestSession(t, filepath.Join(t.TempDir(), "web.settings.json"))
	loud := float32(2)
	for _, change := range []AudioChange{
		{Name: "announceVolume", Number: &loud},
		{Name: "announceVoice", Choice: "robot"},
		{Name: "announceLanguage", Choice: "de"},
	} {
		if err := s.UpdateAudio(change); err == nil {
			t.Fatalf("%s accepted an invalid value", change.Name)
		}
	}
	if got := s.Core.Announcements(); got != soundprefs.DefaultAnnouncements() {
		t.Fatalf("invalid change altered settings: %+v", got)
	}
}

func TestOldProfileKeepsAnnouncementDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web.settings.json")
	if err := os.WriteFile(path, []byte(`{"settings":{"gain":1.2,"noise":true,"noiseSensitivity":1,"vadMode":"hybrid","vadSensitivity":0.5,"soundVolume":0.7,"soundPack":"soft","muteOnAway":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := announceTestSession(t, path)
	s.loadAudioProfile()
	if got := s.Core.Announcements(); got != soundprefs.DefaultAnnouncements() {
		t.Fatalf("profile without announcement fields = %+v", got)
	}
}
