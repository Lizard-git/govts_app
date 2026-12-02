package voiceprompts

import (
	"testing"
	"time"

	"uniclog.io/sonoryx/internal/soundprefs"
)

// Every combination a clip exists for: 3 languages × 2 voices × 4 phrases.
var (
	clipLanguages = []string{soundprefs.AnnounceLanguageRussian, soundprefs.AnnounceLanguageEnglish, soundprefs.AnnounceLanguageKyrgyz}
	clipVoices    = []string{soundprefs.AnnounceVoiceFemale, soundprefs.AnnounceVoiceMale}
	clipPhrases   = []Phrase{Joined, Left, Away, Returned}
)

func TestEveryEmbeddedClipDecodes(t *testing.T) {
	for _, language := range clipLanguages {
		for _, voice := range clipVoices {
			for _, phrase := range clipPhrases {
				samples, err := PCM(language, voice, phrase)
				if err != nil {
					t.Fatalf("%s/%s/%s: %v", language, voice, phrase, err)
				}
				if d := Duration(samples); d < 500*time.Millisecond || d > 3*time.Second {
					t.Fatalf("%s/%s/%s lasts %v", language, voice, phrase, d)
				}
				peak := 0
				for _, v := range samples {
					peak = max(peak, abs(int(v)))
				}
				if peak < 3000 || peak > 32767 {
					t.Fatalf("%s/%s/%s peak %d is not normalised speech", language, voice, phrase, peak)
				}
			}
		}
	}
}

func TestUnknownSettingsFallBackToDefaultVoice(t *testing.T) {
	want, err := PCM("ru", "female", Joined)
	if err != nil {
		t.Fatal(err)
	}
	got, err := PCM("de", "robot", Joined)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("fallback clip has %d samples, want %d", len(got), len(want))
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
