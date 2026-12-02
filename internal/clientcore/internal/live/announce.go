package client

import (
	"errors"
	"math"
	"time"

	"uniclog.io/sonoryx/internal/audio"
	"uniclog.io/sonoryx/internal/soundprefs"
	"uniclog.io/sonoryx/internal/voiceprompts"
)

// Spoken join, leave, away and return announcements.
//
// Each event of another participant entering or leaving the local channel,
// stepping away or coming back in it, plays its short tone (each with its own
// switch) and then speaks one prerecorded phrase (each with its own switch).
// The mixer starts a phrase only after the tones have finished and
// phraseAfterCue has passed. Phrases play at the common Sonoryx sound volume
// and never overlap: the next one starts announceGap after the previous one
// ends. A run of announcements in one channel is a streak; the first
// announceFullStreak phrases play at full volume, the next one at
// announceDuckGain, and the rest of the streak stays silent. The streak ends
// announceCooldown after the last spoken phrase ended, or when the local
// channel changes. Tones are not part of the streak.
const (
	announceGap = 800 * time.Millisecond
	// phraseAfterCue is the pause between the end of the tones and a phrase.
	phraseAfterCue     = 150 * time.Millisecond
	announceCooldown   = 5 * time.Second
	announceFullStreak = 3
	announceDuckStreak = 4
	announceDuckGain   = float32(0.2)
	// maxAnnouncementFrames bounds one clip to 4 s of 20 ms frames.
	maxAnnouncementFrames = 200
	// announcementSenderID keeps spoken phrases on their own mixer lane, so
	// they overlap tone cues instead of queuing behind them.
	announcementSenderID = math.MaxUint64
)

type announceStreak struct {
	channel uint64
	count   int
	// end is when the last spoken phrase finishes playing.
	end time.Time
}

func (a *AudioControlState) Announcements() soundprefs.Announcements {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.announcements
}

func (a *AudioControlState) SetAnnouncements(value soundprefs.Announcements) error {
	voice, ok := soundprefs.NormalizeAnnounceVoice(value.Voice)
	if !ok {
		return errors.New("unknown announcement voice")
	}
	language, ok := soundprefs.NormalizeAnnounceLanguage(value.Language)
	if !ok {
		return errors.New("unknown announcement language")
	}
	value.Voice, value.Language = voice, language
	a.mu.Lock()
	changed := a.announcements != value
	a.announcements = value
	a.mu.Unlock()
	if changed && a.onChange != nil {
		a.onChange()
	}
	return nil
}

// announcementPhrase maps a join, leave, away or return event to its phrase.
func announcementPhrase(kind NotificationSoundKind) (voiceprompts.Phrase, bool) {
	switch kind {
	case NotificationJoined:
		return voiceprompts.Joined, true
	case NotificationLeft:
		return voiceprompts.Left, true
	case NotificationAway:
		return voiceprompts.Away, true
	case NotificationReturned:
		return voiceprompts.Returned, true
	default:
		return "", false
	}
}

// announcementOn reports whether the phrase of kind is switched on.
func announcementOn(settings soundprefs.Announcements, kind NotificationSoundKind) bool {
	switch kind {
	case NotificationJoined:
		return settings.Join
	case NotificationLeft:
		return settings.Leave
	case NotificationAway:
		return settings.Away
	case NotificationReturned:
		return settings.Returned
	default:
		return false
	}
}

// isPeerEvent reports the kinds an event of another participant of the local
// channel produces: join, leave, away and return.
func isPeerEvent(kind NotificationSoundKind) bool {
	_, ok := announcementPhrase(kind)
	return ok
}

// queuePeerEventLocked plays the tone of another participant's event and then
// its phrase; each follows its own switch. The local away button plays only
// the tone, through queueNotificationSoundLocked. The caller holds s.mu.
func (s *State) queuePeerEventLocked(kind NotificationSoundKind) {
	s.queueNotificationSoundLocked(kind)
	s.queueAnnouncementLocked(kind)
}

// queueAnnouncementLocked schedules the phrase of another participant's event.
// The caller holds s.mu.
func (s *State) queueAnnouncementLocked(kind NotificationSoundKind) {
	phrase, ok := announcementPhrase(kind)
	if !ok {
		return
	}
	settings := s.Audio.Announcements()
	if !announcementOn(settings, kind) {
		audio.SoundLogf("announcement skipped: phrase=%s reason=disabled", phrase)
		return
	}
	deafened, epoch := s.Audio.PlaybackSnapshot()
	if deafened {
		audio.SoundLogf("announcement skipped: phrase=%s reason=deafened", phrase)
		return
	}
	_, volume := s.Audio.SoundSnapshot()
	if volume <= 0 {
		audio.SoundLogf("announcement skipped: phrase=%s reason=volume", phrase)
		return
	}
	samples, err := voiceprompts.PCM(settings.Language, settings.Voice, phrase)
	if err != nil {
		audio.SoundLogf("announcement skipped: phrase=%s reason=clip error=%v", phrase, err)
		return
	}
	now := time.Now()
	streak := &s.announceStreak
	if streak.channel != uint64(s.channelID) || !now.Before(streak.end.Add(announceCooldown)) {
		*streak = announceStreak{channel: uint64(s.channelID)}
	}
	streak.count++
	switch {
	case streak.count <= announceFullStreak:
	case streak.count == announceDuckStreak:
		volume *= announceDuckGain
	default:
		audio.SoundLogf("announcement skipped: phrase=%s reason=streak count=%d", phrase, streak.count)
		return
	}
	start := now
	if next := streak.end.Add(announceGap); next.After(start) {
		start = next
	}
	streak.end = start.Add(voiceprompts.Duration(samples))
	notice := NotificationSound{Kind: kind, PlaybackEpoch: epoch, Volume: volume, Speech: samples, NotBefore: start}
	s.sendNotificationLocked(notice)
	audio.SoundLogf("announcement queued: phrase=%s streak=%d delay_ms=%d volume=%.2f", phrase, streak.count, start.Sub(now).Milliseconds(), volume)
}

// announcementFrames scales a spoken clip into 20 ms mixer frames.
func announcementFrames(sound NotificationSound) []audio.MediaPCMFrame {
	volume := float64(sound.Volume)
	if volume <= 0 || len(sound.Speech) == 0 {
		return nil
	}
	if volume > 1 {
		volume = 1
	}
	const frameSamples = voiceprompts.FrameSamples
	count := (len(sound.Speech) + frameSamples - 1) / frameSamples
	if count > maxAnnouncementFrames {
		return nil
	}
	frames := make([]audio.MediaPCMFrame, 0, count)
	for start := 0; start < len(sound.Speech); start += frameSamples {
		chunk := make([]int16, frameSamples)
		for i, v := range sound.Speech[start:min(start+frameSamples, len(sound.Speech))] {
			chunk[i] = int16(float64(v) * volume)
		}
		frames = append(frames, audio.MediaPCMFrame{PlaybackEpoch: sound.PlaybackEpoch, SenderID: announcementSenderID, Samples: chunk, Duration: 20 * time.Millisecond})
	}
	frames[0].Cue = uint8(sound.Kind)
	return frames
}

// announcementKinds is the order the preview speaks the phrases in.
var announcementKinds = []NotificationSoundKind{NotificationJoined, NotificationLeft, NotificationAway, NotificationReturned}

// AnnouncementPreview returns every phrase of the selected voice and
// language at the common sound volume.
func (a *AudioControlState) AnnouncementPreview() [][]int16 {
	settings := a.Announcements()
	_, volume := a.SoundSnapshot()
	var out [][]int16
	for _, kind := range announcementKinds {
		phrase, _ := announcementPhrase(kind)
		samples, err := voiceprompts.PCM(settings.Language, settings.Voice, phrase)
		if err != nil {
			continue
		}
		scaled := make([]int16, len(samples))
		for i, v := range samples {
			scaled[i] = int16(float32(v) * volume)
		}
		out = append(out, scaled)
	}
	return out
}

// PlayAnnouncementPreview speaks the phrase of kind through the session
// mixer, outside any streak and whether or not that announcement is on. It
// returns the phrase length, or zero when nothing will play.
func (s *State) PlayAnnouncementPreview(kind NotificationSoundKind) time.Duration {
	phrase, ok := announcementPhrase(kind)
	if !ok {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	settings := s.Audio.Announcements()
	deafened, epoch := s.Audio.PlaybackSnapshot()
	_, volume := s.Audio.SoundSnapshot()
	if deafened || volume <= 0 {
		return 0
	}
	samples, err := voiceprompts.PCM(settings.Language, settings.Voice, phrase)
	if err != nil {
		return 0
	}
	s.sendNotificationLocked(NotificationSound{Kind: kind, PlaybackEpoch: epoch, Volume: volume, Speech: samples, NotBefore: time.Now()})
	return voiceprompts.Duration(samples)
}
