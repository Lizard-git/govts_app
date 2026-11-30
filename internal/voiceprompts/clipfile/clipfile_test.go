package clipfile

import (
	"math"
	"testing"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	samples := make([]int16, FrameSamples*5+123)
	for i := range samples {
		samples[i] = int16(8000 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
	}
	data, err := Encode(samples)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != len(samples) {
		t.Fatalf("decoded %d samples, want %d", len(decoded), len(samples))
	}
	energy := 0.0
	for _, v := range decoded {
		energy += float64(v) * float64(v)
	}
	if rms := math.Sqrt(energy / float64(len(decoded))); rms < 3000 {
		t.Fatalf("decoded tone rms %.0f lost its level", rms)
	}
}

func TestEncodeRejectsEmptyAndLongClips(t *testing.T) {
	if _, err := Encode(nil); err == nil {
		t.Fatal("empty clip encoded")
	}
	if _, err := Encode(make([]int16, maxSamples+1)); err == nil {
		t.Fatal("over-long clip encoded")
	}
}

func TestDecodeRejectsDamagedClips(t *testing.T) {
	data, err := Encode(make([]int16, FrameSamples*2))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"magic":     append([]byte("XXXX"), data[4:]...),
		"truncated": data[:len(data)-1],
		"trailing":  append(append([]byte(nil), data...), 0),
		"header":    data[:headerSize-1],
	}
	for name, damaged := range cases {
		if _, err := Decode(damaged); err == nil {
			t.Fatalf("%s: damaged clip decoded", name)
		}
	}
}

func TestNameListsEveryCombination(t *testing.T) {
	if got := Name("ky", "male", Returned); got != "ky-male-returned.srxp" {
		t.Fatalf("name = %q", got)
	}
	if len(Languages)*len(Voices)*len(Phrases) != 24 {
		t.Fatal("clip set is not 3 languages × 2 voices × 4 phrases")
	}
}
