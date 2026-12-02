package clientcore

import (
	"context"

	client "uniclog.io/sonoryx/internal/clientcore/internal/live"
)

// MemberEvent is another participant entering the local channel (see
// client.MemberEvent). Clients show it; they do not detect it themselves.
type MemberEvent = client.MemberEvent
type MemberEventKind = client.MemberEventKind

const MemberJoined = client.MemberJoined

// SubscribeMembers streams events about other members of the local channel
// until ctx ends or the returned function is called. A slow reader loses the
// oldest events, never blocks the client.
func (a *App) SubscribeMembers(ctx context.Context) (<-chan MemberEvent, func()) {
	return a.state.SubscribeMembers(ctx)
}
