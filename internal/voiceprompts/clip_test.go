package voiceprompts

import (
	"math"
	"testing"

	"uniclog.io/sonoryx/assets"
)

// embeddedClip reads one of the clips in assets/voiceprompts.
func embeddedClip(t *testing.T) []byte {
	t.Helper()
	data, err := assets.VoicePrompts.ReadFile("voiceprompts/" + clipName("ru", "female", Joined))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDecodeEmbeddedClip(t *testing.T) {
	decoded, err := decodeClip(embeddedClip(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) == 0 || len(decoded) > maxSamples {
		t.Fatalf("decoded %d samples", len(decoded))
	}
	energy := 0.0
	for _, v := range decoded {
		energy += float64(v) * float64(v)
	}
	if rms := math.Sqrt(energy / float64(len(decoded))); rms < 300 {
		t.Fatalf("decoded speech rms %.0f lost its level", rms)
	}
}

func TestDecodeRejectsDamagedClips(t *testing.T) {
	data := embeddedClip(t)
	cases := map[string][]byte{
		"magic":     append([]byte("XXXX"), data[4:]...),
		"truncated": data[:len(data)-1],
		"trailing":  append(append([]byte(nil), data...), 0),
		"header":    data[:headerSize-1],
	}
	for name, damaged := range cases {
		if _, err := decodeClip(damaged); err == nil {
			t.Fatalf("%s: damaged clip decoded", name)
		}
	}
}

func TestClipName(t *testing.T) {
	if got := clipName("ky", "male", Returned); got != "ky-male-returned.srxp" {
		t.Fatalf("name = %q", got)
	}
}

func TestEveryClipCombinationIsEmbedded(t *testing.T) {
	entries, err := assets.VoicePrompts.ReadDir("voiceprompts")
	if err != nil {
		t.Fatal(err)
	}
	if want := len(clipLanguages) * len(clipVoices) * len(clipPhrases); len(entries) != want {
		t.Fatalf("embedded clips = %d, want %d", len(entries), want)
	}
}
