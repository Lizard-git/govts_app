package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"uniclog.io/sonoryx/apps/webgateway/internal/webrtcaudio"
	"uniclog.io/sonoryx/internal/clientcore"
	"uniclog.io/sonoryx/internal/domain"
)

var (
	ErrPeerBusy = errors.New("Согласование голоса уже выполняется")
	ErrNoSocket = errors.New("Подключите WebSocket перед запуском голоса")
)

const pageCloseGrace = 3 * time.Second

type Session struct {
	Core           *clientcore.App
	bridge         *webrtcaudio.Bridge
	manager        *Manager
	ctx            context.Context
	cancel         context.CancelFunc
	account, token string

	audioMu     sync.Mutex
	audioPath   string
	volumeScope string
	volumes     map[string]map[int64]map[int64]float32

	// The manager lock protects tab ownership and the idle timer.
	socket         bool
	idle           *time.Timer
	idleGeneration uint64

	peerMu    sync.Mutex
	peer      *webrtcaudio.Peer
	peerID    uint64
	lastOffer time.Time

	errMu      sync.RWMutex
	voiceError string

	// previewCancel stops the running announcement preview. Guarded by previewMu.
	previewMu     sync.Mutex
	previewCancel context.CancelFunc

	// switchMu orders microphone and speaker switches with their cues, as the
	// desktop buttons do.
	switchMu sync.Mutex

	// released is set when Manager.Refused or Abandon freed the account slot
	// before run ended. Guarded by manager.mu.
	released bool

	cueMu          sync.Mutex
	lastMessageCue time.Time
}

func (s *Session) Context() context.Context { return s.ctx }
func (s *Session) Logout()                  { s.cancel() }

// AwaitAdmission waits until Sonoryx accepts or refuses this session's first
// connection, or until ctx ends. Only a refused server password is an error:
// a slow network or any other failure is shown in the workspace instead.
func (s *Session) AwaitAdmission(ctx context.Context) error {
	views, unwatch := s.Core.Subscribe(ctx)
	defer unwatch()
	for {
		if s.Core.Snapshot().ConnectionStatus == clientcore.ConnectionConnected {
			return nil
		}
		switch last := s.Core.LastError(); {
		case strings.Contains(last, "server-password-required"):
			return ErrServerPasswordRequired
		case strings.Contains(last, "server-password-incorrect"):
			return ErrServerPassword
		}
		select {
		case <-ctx.Done():
			return nil
		case <-s.ctx.Done():
			return ErrExpired
		case _, ok := <-views:
			if !ok {
				return nil
			}
		}
	}
}

func (s *Session) scheduleIdle(deadline time.Time) {
	s.idleGeneration++
	generation := s.idleGeneration
	s.idle = time.AfterFunc(time.Until(deadline), func() {
		s.manager.mu.Lock()
		defer s.manager.mu.Unlock()
		if generation == s.idleGeneration && !s.socket {
			s.cancel()
		}
	})
}

func (s *Session) Attach() (func(pageClosed bool), error) {
	s.manager.mu.Lock()
	defer s.manager.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, ErrExpired
	}
	if s.socket {
		return nil, ErrSocketActive
	}
	s.socket = true
	s.idleGeneration++
	s.idle.Stop()
	return func(pageClosed bool) {
		s.manager.mu.Lock()
		defer s.manager.mu.Unlock()
		s.socket = false
		if s.ctx.Err() == nil {
			grace := s.manager.cfg.ReconnectGrace
			if pageClosed {
				grace = min(grace, pageCloseGrace)
			}
			s.scheduleIdle(time.Now().Add(grace))
		}
	}, nil
}

func (s *Session) run() {
	ctx := s.ctx
	events, unsubscribe := s.Core.SubscribeEvents(ctx)
	defer unsubscribe()
	views, unwatch := s.Core.Subscribe(ctx)
	defer unwatch()
	var channel domain.ChannelID
	var udpSession uint64
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-events:
			if s.Core.ServerIdentityChange() != nil {
				s.setError("Ключ сервера Sonoryx изменился. Обратитесь к оператору")
				_ = s.Core.Disconnect(ctx)
			}
		case <-views:
			snapshot := s.Core.Snapshot()
			if snapshot.ChannelID != channel || snapshot.SessionID != udpSession || snapshot.ConnectionStatus != clientcore.ConnectionConnected {
				s.bridge.Flush()
				channel, udpSession = snapshot.ChannelID, snapshot.SessionID
			}
		}
	}
	s.manager.mu.Lock()
	s.idleGeneration++
	s.idle.Stop()
	delete(s.manager.byToken, s.token)
	s.manager.mu.Unlock()
	s.peerMu.Lock()
	s.bridge.SetPeer(0)
	if s.peer != nil {
		s.peer.Close()
		s.peer = nil
	}
	s.peerMu.Unlock()
	// Let an in-flight settings write finish before another session opens the profile.
	s.audioMu.Lock()
	s.audioMu.Unlock()
	_ = s.Core.Close(context.Background())
	s.manager.mu.Lock()
	s.manager.finishLocked(s)
	s.manager.mu.Unlock()
}

func (s *Session) setError(message string) {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	s.voiceError = message
}

func (s *Session) ConnectionError() string {
	s.errMu.RLock()
	defer s.errMu.RUnlock()
	if s.voiceError != "" {
		return s.voiceError
	}
	last := s.Core.LastError()
	switch {
	case last == "":
		return ""
	case strings.Contains(last, "too many new accounts"):
		return "Сервер Sonoryx временно ограничил создание аккаунтов с адреса шлюза. Повторите позже"
	case strings.Contains(last, "too many authentication"), strings.Contains(last, "too many pending"):
		return "Сервер Sonoryx временно ограничил подключения с адреса шлюза. Повторите позже"
	case strings.Contains(last, "server is full"), strings.Contains(last, "too many sessions"):
		return "Сервер Sonoryx достиг своего лимита подключений. Повторите позже"
	case strings.Contains(last, "password"):
		return "Сервер Sonoryx отклонил пароль. Войдите заново с действующим паролем"
	default:
		return "Сервер Sonoryx отклонил подключение или связь завершилась"
	}
}

func (s *Session) Join(ctx context.Context, id domain.ChannelID) error {
	s.bridge.Move(true)
	defer s.bridge.Move(false)
	return s.Core.JoinChannel(ctx, id)
}
func (s *Session) Mute(value bool) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	before, _ := s.Core.AudioSwitches()
	// Core also checks its capture epoch for samples already handed to it.
	if value {
		s.bridge.Mute(true)
	}
	if err := s.Core.SetMuted(value); err != nil {
		return err
	}
	if !value {
		s.bridge.Mute(false)
	}
	if before != value {
		if value {
			s.Core.PlayCue(clientcore.NotificationMicMuted)
		} else {
			s.Core.PlayCue(clientcore.NotificationMicUnmuted)
		}
	}
	return nil
}

// Deafen plays the speaker cue as the desktop does: before cutting playback
// it waits out the cue, after restoring playback it plays the cue.
func (s *Session) Deafen(value bool) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	_, before := s.Core.AudioSwitches()
	if before != value && value {
		s.Core.PlayCue(clientcore.NotificationSpeakerMuted)
		if lead := s.Core.CueLead(clientcore.NotificationSpeakerMuted); lead > 0 {
			select {
			case <-time.After(lead):
			case <-s.ctx.Done():
				return ErrExpired
			}
		}
	}
	if err := s.Core.SetDeafened(value); err != nil {
		return err
	}
	if before != value && !value {
		s.Core.PlayCue(clientcore.NotificationSpeakerUnmuted)
	}
	return nil
}

// MessageReceived plays the incoming message cue. The page finds new
// messages, as the desktop chat store does. Cues closer than messageCueGap
// play once, so a burst of messages or a busy page rings a single time.
func (s *Session) MessageReceived() {
	s.cueMu.Lock()
	now := time.Now()
	if now.Sub(s.lastMessageCue) < messageCueGap {
		s.cueMu.Unlock()
		return
	}
	s.lastMessageCue = now
	s.cueMu.Unlock()
	s.Core.MessageReceived()
}

const messageCueGap = time.Second

func (s *Session) Offer(ctx context.Context, offer webrtc.SessionDescription) (webrtc.SessionDescription, error) {
	if err := webrtcaudio.ValidateOffer(offer); err != nil {
		return webrtc.SessionDescription{}, err
	}
	if !s.peerMu.TryLock() {
		return webrtc.SessionDescription{}, ErrPeerBusy
	}
	defer s.peerMu.Unlock()
	s.manager.mu.Lock()
	attached := s.socket
	s.manager.mu.Unlock()
	if !attached {
		return webrtc.SessionDescription{}, ErrNoSocket
	}
	if s.ctx.Err() != nil {
		return webrtc.SessionDescription{}, ErrExpired
	}
	if time.Since(s.lastOffer) < time.Second {
		return webrtc.SessionDescription{}, ErrPeerBusy
	}
	s.lastOffer = time.Now()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()

	// Close the old peer before starting a replacement. Its media can never
	// enter the new bridge generation or open another Sonoryx session.
	s.bridge.SetPeer(0)
	if s.peer != nil {
		s.peer.Close()
		s.peer = nil
	}
	s.peerID++
	cfg := s.manager.cfg
	peer, err := webrtcaudio.NewPeer(cfg.ICE, cfg.ICEPortMin, cfg.ICEPortMax, s.bridge, s.peerID, &s.manager.Audio)
	if err != nil {
		s.manager.Audio.Failures.Add(1)
		return webrtc.SessionDescription{}, err
	}
	answer, err := peer.Answer(ctx, offer)
	if err != nil || ctx.Err() != nil {
		peer.Close()
		s.manager.Audio.Failures.Add(1)
		if err == nil {
			err = ctx.Err()
		}
		return webrtc.SessionDescription{}, err
	}
	s.peer = peer
	s.bridge.SetPeer(s.peerID)
	return answer, nil
}
