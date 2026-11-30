package clientcore

import (
	"context"
	"time"

	voiceclient "uniclog.io/sonoryx/internal/clientcore/internal/live"
)

func (a *App) SoundPreviewSettings() (string, float32) { return a.state.Audio.SoundSnapshot() }

func (a *App) RenderSoundPreview(pack string, volume float32) [][]int16 {
	kinds := voiceclient.PreviewSoundKinds()
	samples := make([][]int16, 0, len(kinds))
	for _, kind := range kinds {
		samples = append(samples, voiceclient.RenderNotificationPCM(pack, volume, kind))
	}
	return samples
}

func (a *App) PlaySoundPreviewInSession(ctx context.Context, pack string) bool {
	_, connected, _ := a.AudioConnectionState()
	deafened, _ := a.state.Audio.PlaybackSnapshot()
	if !connected || deafened {
		return false
	}
	_, volume := a.state.Audio.SoundSnapshot()
	for _, kind := range voiceclient.PreviewSoundKinds() {
		samples := voiceclient.RenderNotificationPCM(pack, volume, kind)
		a.state.PlayPreviewNotification(kind)
		wait := time.Duration(len(samples)) * time.Second / 48000
		if wait < 20*time.Millisecond {
			wait = 20 * time.Millisecond
		}
		wait += 100 * time.Millisecond
		select {
		case <-ctx.Done():
			return true
		case <-time.After(wait):
		}
	}
	return true
}

// AnnouncementPreviewVolume is the volume of the spoken phrases.
func (a *App) AnnouncementPreviewVolume() float32 { return a.state.Audio.Announcements().Volume }

// RenderAnnouncementPreview returns every phrase, scaled, for a player
// outside the session.
func (a *App) RenderAnnouncementPreview() [][]int16 { return a.state.Audio.AnnouncementPreview() }

// PlayAnnouncementPreviewInSession speaks every phrase through the session
// mixer. It reports false when no connected session can play them.
func (a *App) PlayAnnouncementPreviewInSession(ctx context.Context) bool {
	_, connected, _ := a.AudioConnectionState()
	deafened, _ := a.state.Audio.PlaybackSnapshot()
	if !connected || deafened {
		return false
	}
	for _, kind := range []voiceclient.NotificationSoundKind{voiceclient.NotificationJoined, voiceclient.NotificationLeft, voiceclient.NotificationAway, voiceclient.NotificationReturned} {
		wait := a.state.PlayAnnouncementPreview(kind)
		if wait <= 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(wait + 900*time.Millisecond):
		}
	}
	return true
}
