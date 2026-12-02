// Package voiceprompts plays back the prerecorded spoken announcements that
// the client speaks when another participant enters, leaves, steps away or
// comes back in the local channel.
//
// Every clip is one phrase in one language and voice (see clipfile for the
// layout). The clips live in assets/voiceprompts; the whole set is under
// 200 kilobytes, so it is embedded into every client binary and needs no
// network or text-to-speech engine at run time.
package voiceprompts

import (
	"fmt"
	"sync"
	"time"

	"uniclog.io/sonoryx/assets"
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
	data, err := assets.VoicePrompts.ReadFile("voiceprompts/" + name)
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
