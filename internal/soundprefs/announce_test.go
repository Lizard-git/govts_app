package soundprefs

import "testing"

func TestDefaultAnnouncementsSpeakEverythingAtHalfVolume(t *testing.T) {
	got := DefaultAnnouncements()
	if !got.Join || !got.Leave || !got.Away || !got.Returned {
		t.Fatalf("defaults must switch every phrase on: %+v", got)
	}
	if got.Volume != 0.5 || got.Voice != AnnounceVoiceFemale || got.Language != AnnounceLanguageRussian {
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

func TestJoinAndLeaveCuesCanBeSwitchedOff(t *testing.T) {
	for _, id := range []string{CueUserJoin, CueUserLeave} {
		if !KnownCue(id) {
			t.Fatalf("%s is not a known cue", id)
		}
		if SoundCueEnabled(map[string]bool{id: false}, id) {
			t.Fatalf("%s stays on when switched off", id)
		}
	}
	if got := NormalizeSoundCues(map[string]bool{CueUserJoin: false, CueUserLeave: true}); len(got) != 1 || got[CueUserJoin] {
		t.Fatalf("normalized cues = %v", got)
	}
}
