// Package clipfile is the storage layout of the announcement clips embedded
// by internal/voiceprompts: 20 ms Opus frames of 48 kHz mono speech behind a
// small header. It is separate from voiceprompts so cmd/voice-prompts can
// write clips before any exist to embed.
package clipfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"uniclog.io/sonoryx/internal/audio"
	"uniclog.io/sonoryx/internal/domain"
	"uniclog.io/sonoryx/internal/soundprefs"
)

// Phrase is one announcement text.
type Phrase string

const (
	// Joined is "User is in the channel".
	Joined Phrase = "joined"
	// Left is "User left".
	Left Phrase = "left"
	// Away is "User stepped away".
	Away Phrase = "away"
	// Returned is "User is back".
	Returned Phrase = "returned"
)

const (
	SampleRate   = 48000
	FrameSamples = SampleRate * 20 / 1000
	// Bitrate keeps speech transparent at a few kilobytes per clip.
	Bitrate = 40000

	magic   = "SRXP"
	version = 1
	// headerSize is magic, version, three reserved bytes, the sample count
	// (uint32) and the frame count (uint16), little endian. Each frame
	// follows as a uint16 length and the Opus packet.
	headerSize = 4 + 1 + 3 + 4 + 2
	// maxSamples bounds a clip to 4 s; a longer one is not an announcement.
	maxSamples = 4 * SampleRate
)

// Languages, Voices and Phrases list every combination a clip exists for.
var (
	Languages = []string{soundprefs.AnnounceLanguageRussian, soundprefs.AnnounceLanguageEnglish, soundprefs.AnnounceLanguageKyrgyz}
	Voices    = []string{soundprefs.AnnounceVoiceFemale, soundprefs.AnnounceVoiceMale}
	Phrases   = []Phrase{Joined, Left, Away, Returned}
)

// Name is the clip file of one phrase, for example "ru-female-joined.srxp".
func Name(language, voice string, phrase Phrase) string {
	return fmt.Sprintf("%s-%s-%s.srxp", language, voice, phrase)
}

// Duration is the length of samples at SampleRate.
func Duration(samples []int16) time.Duration {
	return time.Duration(len(samples)) * time.Second / SampleRate
}

func codecConfig() audio.CodecConfig {
	return audio.CodecConfig{
		SampleRate: SampleRate, Channels: 1, SamplesPerFrame: FrameSamples,
		Bitrate: Bitrate, Application: domain.OpusApplicationAudio,
	}
}

// Encode packs 48 kHz mono PCM into the clip layout.
func Encode(samples []int16) ([]byte, error) {
	if len(samples) == 0 || len(samples) > maxSamples {
		return nil, fmt.Errorf("clip must hold 1..%d samples, got %d", maxSamples, len(samples))
	}
	encoder, err := audio.NewOpusEncoder(codecConfig())
	if err != nil {
		return nil, err
	}
	frames := (len(samples) + FrameSamples - 1) / FrameSamples
	out := make([]byte, headerSize, headerSize+frames*120)
	copy(out, magic)
	out[4] = version
	binary.LittleEndian.PutUint32(out[8:], uint32(len(samples)))
	binary.LittleEndian.PutUint16(out[12:], uint16(frames))
	frame := make([]int16, FrameSamples)
	for i := 0; i < frames; i++ {
		clear(frame)
		copy(frame, samples[i*FrameSamples:min((i+1)*FrameSamples, len(samples))])
		packet, err := encoder.Encode(frame)
		if err != nil {
			return nil, err
		}
		if len(packet) == 0 || len(packet) > 0xffff {
			return nil, errors.New("opus packet size out of range")
		}
		out = binary.LittleEndian.AppendUint16(out, uint16(len(packet)))
		out = append(out, packet...)
	}
	return out, nil
}

// Decode reads a clip written by Encode.
func Decode(data []byte) ([]int16, error) {
	if len(data) < headerSize || string(data[:4]) != magic || data[4] != version {
		return nil, errors.New("not a voice prompt clip")
	}
	total := int(binary.LittleEndian.Uint32(data[8:]))
	frames := int(binary.LittleEndian.Uint16(data[12:]))
	if total <= 0 || total > maxSamples || frames != (total+FrameSamples-1)/FrameSamples {
		return nil, errors.New("voice prompt header is inconsistent")
	}
	decoder, err := audio.NewOpusDecoder(codecConfig())
	if err != nil {
		return nil, err
	}
	samples := make([]int16, 0, frames*FrameSamples)
	rest := data[headerSize:]
	for i := 0; i < frames; i++ {
		if len(rest) < 2 {
			return nil, errors.New("voice prompt is truncated")
		}
		size := int(binary.LittleEndian.Uint16(rest))
		if size == 0 || len(rest) < 2+size {
			return nil, errors.New("voice prompt is truncated")
		}
		pcm, err := decoder.Decode(rest[2 : 2+size])
		if err != nil {
			return nil, err
		}
		samples = append(samples, pcm...)
		rest = rest[2+size:]
	}
	if len(rest) != 0 {
		return nil, errors.New("voice prompt has trailing data")
	}
	if len(samples) < total {
		return nil, errors.New("voice prompt decoded short")
	}
	return samples[:total], nil
}
