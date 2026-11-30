package voiceprompts

import (
	"testing"
	"time"

	"uniclog.io/sonoryx/internal/voiceprompts/clipfile"
)

func TestEveryEmbeddedClipDecodes(t *testing.T) {
	for _, language := range clipfile.Languages {
		for _, voice := range clipfile.Voices {
			for _, phrase := range clipfile.Phrases {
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
