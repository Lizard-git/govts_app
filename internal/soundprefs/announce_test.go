package soundprefs

import "testing"

func TestDefaultAnnouncementsSpeakEverything(t *testing.T) {
	got := DefaultAnnouncements()
	if !got.Join || !got.Leave || !got.Away || !got.Returned {
		t.Fatalf("defaults must switch every phrase on: %+v", got)
	}
	if got.Voice != AnnounceVoiceFemale || got.Language != AnnounceLanguageRussian {
		t.Fatalf("defaults = %+v", got)
	}
}

func TestNormalizeAnnounceVoiceAndLanguage(t *testing.T) {
	for _, voice := range []string{AnnounceVoiceFemale, AnnounceVoiceMale} {
		if got, ok := NormalizeAnnounceVoice(voice); !ok || got != voice {
			t.Fatalf("voice %q rejected", voice)
		}
	}
	if got, ok := NormalizeAnnounceVoice("robot"); ok || got != DefaultAnnounceVoice {
		t.Fatalf("unknown voice = %q, %v", got, ok)
	}
	for _, language := range []string{"ru", "en", "ky"} {
		if got, ok := NormalizeAnnounceLanguage(language); !ok || got != language {
			t.Fatalf("language %q rejected", language)
		}
	}
	if got, ok := NormalizeAnnounceLanguage(""); ok || got != DefaultAnnounceLanguage {
		t.Fatalf("empty language = %q, %v", got, ok)
	}
}

// Joins and leaves of other participants have no tone, so a switch saved by an
// earlier build is dropped.
func TestJoinAndLeaveHaveNoCueSwitch(t *testing.T) {
	for _, id := range []string{"user-join", "user-leave"} {
		if KnownCue(id) {
			t.Fatalf("%s is still a cue", id)
		}
	}
	if got := NormalizeSoundCues(map[string]bool{"user-join": false, "user-leave": false}); len(got) != 0 {
		t.Fatalf("normalized cues = %v", got)
	}
}
