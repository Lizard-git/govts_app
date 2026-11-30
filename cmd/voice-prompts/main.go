// Command voice-prompts rebuilds the embedded announcement clips of
// internal/voiceprompts from WAV recordings.
//
//	go run ./cmd/voice-prompts -in <dir with WAV files> [-out internal/voiceprompts/clips]
//
// The input directory holds one 16-bit PCM WAV per clip, named like the clip:
// <language>-<voice>-<phrase>.wav, for example ru-female-joined.wav. Any
// sample rate and channel count is accepted. Every recording is mixed to mono,
// resampled to 48 kHz, trimmed of leading and trailing silence, brought to one
// common loudness with a peak ceiling, faded at both ends and encoded as Opus.
// The tool refuses to write anything unless every clip is present.
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"uniclog.io/sonoryx/internal/voiceprompts/clipfile"
)

const (
	// targetRMS and peakCeiling are in full-scale units (-20 dBFS, -1.5 dBFS).
	targetRMS   = 0.1
	peakCeiling = 0.84
	// silenceLevel is the trim threshold (about -46 dBFS).
	silenceLevel = 0.005
	leadPad      = clipfile.SampleRate * 15 / 1000
	tailPad      = clipfile.SampleRate * 60 / 1000
	fadeSamples  = clipfile.SampleRate * 8 / 1000
)

func main() {
	in := flag.String("in", "", "directory with <language>-<voice>-<phrase>.wav recordings")
	out := flag.String("out", filepath.Join("internal", "voiceprompts", "clips"), "output directory for .srxp clips")
	flag.Parse()
	if *in == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*in, *out); err != nil {
		fmt.Fprintln(os.Stderr, "voice-prompts:", err)
		os.Exit(1)
	}
}

func run(in, out string) error {
	type clip struct {
		name string
		data []byte
		secs float64
	}
	var built []clip
	for _, language := range clipfile.Languages {
		for _, voice := range clipfile.Voices {
			for _, phrase := range clipfile.Phrases {
				name := clipfile.Name(language, voice, phrase)
				source := filepath.Join(in, strings.TrimSuffix(name, ".srxp")+".wav")
				samples, rate, err := readWAV(source)
				if err != nil {
					return fmt.Errorf("%s: %w", source, err)
				}
				pcm := prepare(resample(samples, rate, clipfile.SampleRate))
				data, err := clipfile.Encode(pcm)
				if err != nil {
					return fmt.Errorf("%s: %w", source, err)
				}
				if _, err := clipfile.Decode(data); err != nil {
					return fmt.Errorf("%s: round trip: %w", source, err)
				}
				built = append(built, clip{name: name, data: data, secs: float64(len(pcm)) / clipfile.SampleRate})
			}
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	total := 0
	for _, c := range built {
		if err := os.WriteFile(filepath.Join(out, c.name), c.data, 0o644); err != nil {
			return err
		}
		total += len(c.data)
		fmt.Printf("%-24s %5.2f s %6d bytes\n", c.name, c.secs, len(c.data))
	}
	fmt.Printf("%d clips, %d bytes\n", len(built), total)
	return nil
}

// readWAV returns mono samples in [-1, 1] and the sample rate of a 16-bit PCM WAV.
func readWAV(path string) ([]float64, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, 0, errors.New("not a RIFF/WAVE file")
	}
	var channels, bits, format int
	var rate int
	var body []byte
	for rest := data[12:]; len(rest) >= 8; {
		id, size := string(rest[:4]), int(binary.LittleEndian.Uint32(rest[4:8]))
		if size < 0 || 8+size > len(rest) {
			size = len(rest) - 8
		}
		chunk := rest[8 : 8+size]
		switch id {
		case "fmt ":
			if len(chunk) < 16 {
				return nil, 0, errors.New("short fmt chunk")
			}
			format = int(binary.LittleEndian.Uint16(chunk[0:]))
			channels = int(binary.LittleEndian.Uint16(chunk[2:]))
			rate = int(binary.LittleEndian.Uint32(chunk[4:]))
			bits = int(binary.LittleEndian.Uint16(chunk[14:]))
		case "data":
			body = chunk
		}
		rest = rest[min(len(rest), 8+size+size%2):]
	}
	if (format != 1 && format != 0xfffe) || bits != 16 || channels < 1 || rate < 8000 || body == nil {
		return nil, 0, fmt.Errorf("need 16-bit PCM, got format=%d bits=%d channels=%d rate=%d", format, bits, channels, rate)
	}
	frames := len(body) / (2 * channels)
	samples := make([]float64, frames)
	for i := range samples {
		sum := 0.0
		for c := 0; c < channels; c++ {
			sum += float64(int16(binary.LittleEndian.Uint16(body[(i*channels+c)*2:])))
		}
		samples[i] = sum / float64(channels) / 32768
	}
	return samples, rate, nil
}

// resample converts with a Kaiser-windowed sinc, low-passed below the lower
// of the two Nyquist frequencies.
func resample(in []float64, from, to int) []float64 {
	if from == to {
		return in
	}
	const taps = 32
	ratio := float64(to) / float64(from)
	cutoff := math.Min(1, ratio) * 0.95
	out := make([]float64, int(math.Ceil(float64(len(in))*ratio)))
	beta := 8.6
	i0beta := besselI0(beta)
	for n := range out {
		pos := float64(n) / ratio
		center := int(math.Floor(pos))
		sum, weight := 0.0, 0.0
		for k := center - taps + 1; k <= center+taps; k++ {
			x := pos - float64(k)
			w := x / float64(taps)
			if w <= -1 || w >= 1 {
				continue
			}
			window := besselI0(beta*math.Sqrt(1-w*w)) / i0beta
			arg := math.Pi * x * cutoff
			sinc := cutoff
			if arg != 0 {
				sinc = cutoff * math.Sin(arg) / arg
			}
			coefficient := sinc * window
			weight += coefficient
			if k >= 0 && k < len(in) {
				sum += in[k] * coefficient
			}
		}
		if weight != 0 {
			out[n] = sum / weight
		}
	}
	return out
}

func besselI0(x float64) float64 {
	sum, term := 1.0, 1.0
	for k := 1; k < 50; k++ {
		term *= (x / (2 * float64(k))) * (x / (2 * float64(k)))
		sum += term
		if term < 1e-12*sum {
			break
		}
	}
	return sum
}

// prepare trims silence, levels loudness, fades the ends and pads the clip.
func prepare(in []float64) []int16 {
	start, end := 0, len(in)
	for start < end && math.Abs(in[start]) < silenceLevel {
		start++
	}
	for end > start && math.Abs(in[end-1]) < silenceLevel {
		end--
	}
	// Keep the breath before the first and after the last loud sample.
	start = max(0, start-clipfile.SampleRate*20/1000)
	end = min(len(in), end+clipfile.SampleRate*40/1000)
	speech := append([]float64(nil), in[start:end]...)
	energy, peak := 0.0, 0.0
	for _, v := range speech {
		energy += v * v
		peak = math.Max(peak, math.Abs(v))
	}
	if len(speech) == 0 || peak == 0 {
		return make([]int16, clipfile.FrameSamples)
	}
	gain := targetRMS / math.Sqrt(energy/float64(len(speech)))
	if peak*gain > peakCeiling {
		gain = peakCeiling / peak
	}
	for i := range speech {
		fade := 1.0
		if i < fadeSamples {
			fade = float64(i) / fadeSamples
		}
		if tail := len(speech) - 1 - i; tail < fadeSamples {
			fade = math.Min(fade, float64(tail)/fadeSamples)
		}
		speech[i] *= gain * fade
	}
	out := make([]int16, leadPad+len(speech)+tailPad)
	for i, v := range speech {
		out[leadPad+i] = int16(math.Round(math.Max(-32768, math.Min(32767, v*32767))))
	}
	return out
}
