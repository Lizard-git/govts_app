package client

import (
	"testing"
	"time"

	"uniclog.io/sonoryx/internal/domain"
	"uniclog.io/sonoryx/internal/soundprefs"
	"uniclog.io/sonoryx/internal/voiceprompts"
)

func drainNotices(s *State) []NotificationSound {
	var out []NotificationSound
	for {
		select {
		case notice := <-s.NotificationSounds():
			out = append(out, notice)
		default:
			return out
		}
	}
}

func queueAnnouncements(s *State, kind NotificationSoundKind, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 0; i < n; i++ {
		s.queueAnnouncementLocked(kind)
	}
}

// cueVolume is the common Sonoryx sound volume the phrases play at.
func cueVolume(s *State) float32 {
	_, volume := s.Audio.SoundSnapshot()
	return volume
}

func TestAnnouncementStreakDucksFourthAndSilencesRest(t *testing.T) {
	s := liveTestState()
	queueAnnouncements(s, NotificationJoined, 6)
	notices := drainNotices(s)
	if len(notices) != 4 {
		t.Fatalf("announcements = %d, want 4", len(notices))
	}
	full := cueVolume(s)
	want := []float32{full, full, full, full * announceDuckGain}
	for i, notice := range notices {
		if len(notice.Speech) == 0 || notice.Kind != NotificationJoined {
			t.Fatalf("notice %d is not a join phrase: %+v", i, notice.Kind)
		}
		if notice.Volume != want[i] {
			t.Fatalf("notice %d volume = %v, want %v", i, notice.Volume, want[i])
		}
		if i > 0 {
			previous := notices[i-1]
			earliest := previous.NotBefore.Add(voiceprompts.Duration(previous.Speech) + announceGap)
			if notice.NotBefore.Before(earliest) {
				t.Fatalf("notice %d starts %v before the gap after the previous phrase", i, earliest.Sub(notice.NotBefore))
			}
		}
	}
}

func TestAnnouncementFollowsCommonSoundVolume(t *testing.T) {
	s := liveTestState()
	if err := s.Audio.SetSoundVolume(0.3); err != nil {
		t.Fatal(err)
	}
	queueAnnouncements(s, NotificationJoined, 1)
	if notices := drainNotices(s); len(notices) != 1 || notices[0].Volume != 0.3 {
		t.Fatalf("phrase at sound volume 0.3: %+v", notices)
	}
}

func TestAnnouncementStreakResetsAfterCooldownAndChannelChange(t *testing.T) {
	s := liveTestState()
	queueAnnouncements(s, NotificationLeft, 5)
	drainNotices(s)

	s.mu.Lock()
	s.announceStreak.end = time.Now().Add(-announceCooldown - time.Millisecond)
	s.mu.Unlock()
	queueAnnouncements(s, NotificationLeft, 1)
	notices := drainNotices(s)
	if len(notices) != 1 || notices[0].Volume != cueVolume(s) {
		t.Fatalf("after cooldown: %d notices, want one at full volume", len(notices))
	}

	queueAnnouncements(s, NotificationLeft, 4)
	drainNotices(s)
	s.SetChannelID(2)
	queueAnnouncements(s, NotificationJoined, 1)
	notices = drainNotices(s)
	if len(notices) != 1 || notices[0].Volume != cueVolume(s) {
		t.Fatalf("after channel change: %d notices, want one at full volume", len(notices))
	}
	s.mu.RLock()
	count := s.announceStreak.count
	s.mu.RUnlock()
	if count != 1 {
		t.Fatalf("streak after channel change = %d, want 1", count)
	}
}

// toneThenPhrase reports whether notices are the tone of kind followed by its
// spoken phrase.
func toneThenPhrase(notices []NotificationSound, kind NotificationSoundKind) bool {
	return len(notices) == 2 && notices[0].Kind == kind && len(notices[0].Speech) == 0 &&
		notices[1].Kind == kind && len(notices[1].Speech) > 0
}

func TestJoinAndLeavePlayToneThenPhrase(t *testing.T) {
	s := liveTestState()
	gen := s.Generation()
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantMoved, Revision: 11, SessionID: 2, ChannelID: 2}) {
		t.Fatal("move out was not applied")
	}
	if notices := drainNotices(s); !toneThenPhrase(notices, NotificationLeft) {
		t.Fatalf("leave: %+v", notices)
	}

	settings := s.Audio.Announcements()
	settings.Join = false
	if err := s.Audio.SetAnnouncements(settings); err != nil {
		t.Fatal(err)
	}
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantMoved, Revision: 12, SessionID: 2, ChannelID: 1}) {
		t.Fatal("move in was not applied")
	}
	if notices := drainNotices(s); len(notices) != 1 || len(notices[0].Speech) != 0 || notices[0].Kind != NotificationJoined {
		t.Fatalf("join with announcement off should play only the tone: %+v", notices)
	}

	if err := s.Audio.SetSoundCue(soundprefs.CueUserJoin, false); err != nil {
		t.Fatal(err)
	}
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantMoved, Revision: 13, SessionID: 2, ChannelID: 2}) {
		t.Fatal("second move out was not applied")
	}
	drainNotices(s)
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantMoved, Revision: 14, SessionID: 2, ChannelID: 1}) {
		t.Fatal("second move in was not applied")
	}
	if notices := drainNotices(s); len(notices) != 0 {
		t.Fatalf("join with tone and announcement off should be silent: %+v", notices)
	}
}

func TestAwayAndReturnAnnouncedOnlyForOthers(t *testing.T) {
	s := liveTestState()
	s.PlayNotification(NotificationAway)
	if notices := drainNotices(s); len(notices) != 1 || len(notices[0].Speech) != 0 {
		t.Fatalf("own away button should play only the tone: %+v", notices)
	}

	gen := s.Generation()
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantPresence, Revision: 11, SessionID: 2, Away: true}) {
		t.Fatal("away was not applied")
	}
	if notices := drainNotices(s); !toneThenPhrase(notices, NotificationAway) {
		t.Fatalf("peer away: %+v", notices)
	}
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantPresence, Revision: 12, SessionID: 2, Away: false}) {
		t.Fatal("return was not applied")
	}
	if notices := drainNotices(s); !toneThenPhrase(notices, NotificationReturned) {
		t.Fatalf("peer return: %+v", notices)
	}

	settings := s.Audio.Announcements()
	settings.Away = false
	if err := s.Audio.SetAnnouncements(settings); err != nil {
		t.Fatal(err)
	}
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantPresence, Revision: 13, SessionID: 2, Away: true}) {
		t.Fatal("second away was not applied")
	}
	if notices := drainNotices(s); len(notices) != 1 || len(notices[0].Speech) != 0 || notices[0].Kind != NotificationAway {
		t.Fatalf("peer away with announcement off should play only the tone: %+v", notices)
	}
}

func TestAnnouncementSkippedWhileDeafenedOrSilent(t *testing.T) {
	s := liveTestState()
	s.Audio.SetDeafened(true)
	queueAnnouncements(s, NotificationJoined, 1)
	if notices := drainNotices(s); len(notices) != 0 {
		t.Fatalf("deafened: %d notices", len(notices))
	}
	s.Audio.SetDeafened(false)
	if err := s.Audio.SetSoundVolume(0); err != nil {
		t.Fatal(err)
	}
	queueAnnouncements(s, NotificationJoined, 1)
	if notices := drainNotices(s); len(notices) != 0 {
		t.Fatalf("volume 0: %d notices", len(notices))
	}
}

func TestSetAnnouncementsValidatesAndDefaults(t *testing.T) {
	a := NewAudioControlState(nil)
	if got := a.Announcements(); got != soundprefs.DefaultAnnouncements() {
		t.Fatalf("defaults = %+v", got)
	}
	valid := soundprefs.Announcements{Join: true, Voice: "male", Language: "ky"}
	for _, bad := range []soundprefs.Announcements{
		{Voice: "robot", Language: "ru"},
		{Voice: "male", Language: "de"},
	} {
		if err := a.SetAnnouncements(bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if err := a.SetAnnouncements(valid); err != nil {
		t.Fatal(err)
	}
	if got := a.Announcements(); got != valid {
		t.Fatalf("stored %+v, want %+v", got, valid)
	}
}

func TestAnnouncementFramesScaleOnOwnLane(t *testing.T) {
	speech := make([]int16, voiceprompts.FrameSamples*2+10)
	for i := range speech {
		speech[i] = 10000
	}
	frames := announcementFrames(NotificationSound{Kind: NotificationJoined, PlaybackEpoch: 7, Volume: 0.5, Speech: speech})
	if len(frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(frames))
	}
	for i, frame := range frames {
		if frame.SenderID != announcementSenderID || frame.PlaybackEpoch != 7 || len(frame.Samples) != voiceprompts.FrameSamples {
			t.Fatalf("frame %d: sender=%d epoch=%d samples=%d", i, frame.SenderID, frame.PlaybackEpoch, len(frame.Samples))
		}
	}
	if frames[0].Samples[0] != 5000 || frames[2].Samples[9] != 5000 || frames[2].Samples[10] != 0 {
		t.Fatal("clip was not scaled to half volume and padded with silence")
	}
	if frames[0].Cue != uint8(NotificationJoined) || frames[1].Cue != 0 {
		t.Fatal("only the first frame carries the cue mark")
	}
	if announcementFrames(NotificationSound{Volume: 0, Speech: speech}) != nil {
		t.Fatal("silent phrase produced frames")
	}
}

func TestAnnouncementPreviewHasEveryPhrase(t *testing.T) {
	a := NewAudioControlState(nil)
	preview := a.AnnouncementPreview()
	if len(preview) != 4 {
		t.Fatalf("preview phrases = %d, want 4", len(preview))
	}
	for i, samples := range preview {
		if len(samples) == 0 {
			t.Fatalf("phrase %d is empty", i)
		}
	}
}
