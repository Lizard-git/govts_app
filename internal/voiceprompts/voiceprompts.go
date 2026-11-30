// Package voiceprompts holds the prerecorded spoken announcements that the
// client plays when another participant enters or leaves the local channel.
//
// Every clip is one phrase in one language and voice (see clipfile for the
// layout). The whole set is about a hundred kilobytes, so it is embedded into
// every client binary and needs no network or text-to-speech engine at run
// time. cmd/voice-prompts rebuilds the clips from WAV recordings.
package voiceprompts

import (
	"embed"
	"fmt"
	"sync"
	"time"

	"uniclog.io/sonoryx/internal/soundprefs"
	"uniclog.io/sonoryx/internal/voiceprompts/clipfile"
)

type Phrase = clipfile.Phrase

const (
	Joined       = clipfile.Joined
	Left         = clipfile.Left
	Away         = clipfile.Away
	Returned     = clipfile.Returned
	SampleRate   = clipfile.SampleRate
	FrameSamples = clipfile.FrameSamples
)

//go:embed clips/*.srxp
var clips embed.FS

var (
	cacheMu sync.Mutex
	cache   = map[string][]int16{}
)

// PCM returns the decoded 48 kHz mono clip. The slice is shared between
// callers and must not be modified. Unknown language or voice values fall
// back to the defaults, so a stale setting still speaks.
func PCM(language, voice string, phrase Phrase) ([]int16, error) {
	language, _ = soundprefs.NormalizeAnnounceLanguage(language)
	voice, _ = soundprefs.NormalizeAnnounceVoice(voice)
	name := clipfile.Name(language, voice, phrase)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if samples, ok := cache[name]; ok {
		return samples, nil
	}
	data, err := clips.ReadFile("clips/" + name)
	if err != nil {
		return nil, fmt.Errorf("voice prompt %s: %w", name, err)
	}
	samples, err := clipfile.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("voice prompt %s: %w", name, err)
	}
	cache[name] = samples
	return samples, nil
}

// Duration is the playing time of a clip.
func Duration(samples []int16) time.Duration { return clipfile.Duration(samples) }
