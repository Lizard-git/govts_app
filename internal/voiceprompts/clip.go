package voiceprompts

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"uniclog.io/sonoryx/internal/audio"
	"uniclog.io/sonoryx/internal/domain"
)

// Clip layout: 20 ms Opus frames of 48 kHz mono speech behind a small header.
// The client only decodes clips.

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

// FrameSamples is one 20 ms frame of a clip.
const FrameSamples = sampleRate * 20 / 1000

const (
	sampleRate = 48000
	// bitrate is the rate the embedded clips were encoded at; it keeps speech
	// transparent at a few kilobytes per clip.
	bitrate = 40000

	magic   = "SRXP"
	version = 1
	// headerSize is magic, version, three reserved bytes, the sample count
	// (uint32) and the frame count (uint16), little endian. Each frame
	// follows as a uint16 length and the Opus packet.
	headerSize = 4 + 1 + 3 + 4 + 2
	// maxSamples bounds a clip to 4 s; a longer one is not an announcement.
	maxSamples = 4 * sampleRate
)

// clipName is the clip file of one phrase, for example "ru-female-joined.srxp".
func clipName(language, voice string, phrase Phrase) string {
	return fmt.Sprintf("%s-%s-%s.srxp", language, voice, phrase)
}

// Duration is the playing time of a clip.
func Duration(samples []int16) time.Duration {
	return time.Duration(len(samples)) * time.Second / sampleRate
}

func codecConfig() audio.CodecConfig {
	return audio.CodecConfig{
		SampleRate: sampleRate, Channels: 1, SamplesPerFrame: FrameSamples,
		Bitrate: bitrate, Application: domain.OpusApplicationAudio,
	}
}

// decodeClip reads one clip of the layout above.
func decodeClip(data []byte) ([]int16, error) {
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
