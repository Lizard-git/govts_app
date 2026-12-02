package client

import (
	"context"
	"testing"

	"uniclog.io/sonoryx/internal/domain"
)

func nextMember(t *testing.T, ch <-chan MemberEvent) (MemberEvent, bool) {
	t.Helper()
	select {
	case event := <-ch:
		return event, true
	default:
		return MemberEvent{}, false
	}
}

func TestMemberJoinedPublishedForOthersEnteringLocalChannel(t *testing.T) {
	s := liveTestState()
	members, stop := s.SubscribeMembers(context.Background())
	defer stop()
	gen := s.Generation()

	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantMoved, Revision: 11, SessionID: 2, ChannelID: 2}) {
		t.Fatal("move out was not applied")
	}
	if event, ok := nextMember(t, members); ok {
		t.Fatalf("leaving published %+v", event)
	}
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantMoved, Revision: 12, SessionID: 2, ChannelID: 1}) {
		t.Fatal("move in was not applied")
	}
	want := MemberEvent{Kind: MemberJoined, SessionID: 2, Name: "bob", ChannelID: 1}
	if event, ok := nextMember(t, members); !ok || event != want {
		t.Fatalf("move in published %+v, %v; want %+v", event, ok, want)
	}

	joined := domain.Participant{SessionID: 3, DisplayName: "carol", ChannelID: 1}
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantJoined, Revision: 13, Participant: joined}) {
		t.Fatal("join was not applied")
	}
	want = MemberEvent{Kind: MemberJoined, SessionID: 3, Name: "carol", ChannelID: 1}
	if event, ok := nextMember(t, members); !ok || event != want {
		t.Fatalf("join published %+v, %v; want %+v", event, ok, want)
	}

	elsewhere := domain.Participant{SessionID: 4, DisplayName: "dave", ChannelID: 2}
	if !s.ApplyEvent(gen, domain.StateEvent{Kind: domain.ParticipantJoined, Revision: 14, Participant: elsewhere}) {
		t.Fatal("join elsewhere was not applied")
	}
	if event, ok := nextMember(t, members); ok {
		t.Fatalf("join of another channel published %+v", event)
	}
}

func TestMemberJoinedSilentForOwnMove(t *testing.T) {
	s := liveTestState()
	members, stop := s.SubscribeMembers(context.Background())
	defer stop()
	if !s.ApplyEvent(s.Generation(), domain.StateEvent{Kind: domain.ParticipantMoved, Revision: 11, SessionID: 1, ChannelID: 2}) {
		t.Fatal("own move was not applied")
	}
	if event, ok := nextMember(t, members); ok {
		t.Fatalf("own move published %+v", event)
	}
}

func TestSubscribeMembersStopsOnCancel(t *testing.T) {
	s := liveTestState()
	ctx, cancel := context.WithCancel(context.Background())
	members, stop := s.SubscribeMembers(ctx)
	defer stop()
	cancel()
	if _, open := <-members; open {
		t.Fatal("stream stayed open after cancel")
	}
}
