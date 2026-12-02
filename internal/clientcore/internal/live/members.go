package client

import (
	"context"

	"uniclog.io/sonoryx/internal/domain"
)

// MemberEventKind is what happened to another member of the local channel.
type MemberEventKind uint8

const (
	// MemberJoined: someone else entered the local channel.
	MemberJoined MemberEventKind = iota + 1
)

// MemberEvent tells the clients about another member of the local channel, so
// none of them has to rediscover it by comparing snapshots. It is published
// where the join cue is decided: for another session entering the channel the
// local user stays in. The first snapshot, a reconnect and a move of our own
// set the baseline and publish nothing.
type MemberEvent struct {
	Kind      MemberEventKind
	SessionID uint64
	Name      string
	ChannelID domain.ChannelID
}

// memberEventBuffer is how many events wait for one subscriber. When the
// buffer is full, the event that has waited longest makes room for the new one.
const memberEventBuffer = 32

// SubscribeMembers streams member events until ctx ends or the returned
// function is called.
func (s *State) SubscribeMembers(ctx context.Context) (<-chan MemberEvent, func()) {
	ch := make(chan MemberEvent, memberEventBuffer)
	s.mu.Lock()
	if s.memberSubscribers == nil {
		s.memberSubscribers = make(map[chan MemberEvent]struct{})
	}
	s.memberSubscribers[ch] = struct{}{}
	s.mu.Unlock()
	unsubscribe := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.memberSubscribers[ch]; ok {
			delete(s.memberSubscribers, ch)
			close(ch)
		}
	}
	stop := context.AfterFunc(ctx, unsubscribe)
	return ch, func() { stop(); unsubscribe() }
}

// publishJoinedLocked publishes another participant entering the local
// channel to every subscriber without blocking. The caller holds s.mu.
func (s *State) publishJoinedLocked(p domain.Participant, channel domain.ChannelID) {
	if p.SessionID == s.sessionID || channel == 0 {
		return
	}
	event := MemberEvent{Kind: MemberJoined, SessionID: p.SessionID, Name: p.DisplayName, ChannelID: channel}
	for ch := range s.memberSubscribers {
		select {
		case ch <- event:
			continue
		default:
		}
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- event:
		default:
		}
	}
}
