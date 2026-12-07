package voice

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"uniclog.io/sonoryx/internal/protocol"
	"uniclog.io/sonoryx/internal/transport/udp"
)

type relayWrite struct {
	recipient uint64
	packet    protocol.VoicePacket
}

// relayCaptureCodec records both single-source and mixed downstream packets.
type relayCaptureCodec struct{ writes []relayWrite }

func (c *relayCaptureCodec) Encode(ctx protocol.DatagramContext, p protocol.VoicePacket) ([]byte, error) {
	c.writes = append(c.writes, relayWrite{ctx.KeyOwnerID, p})
	return []byte{1}, nil
}
func (*relayCaptureCodec) Decode(protocol.DatagramContext, []byte) (protocol.VoicePacket, error) {
	return protocol.VoicePacket{}, errors.New("unused")
}

func relayServerFixture(t *testing.T) (*Hub, *udp.ServerPacketConn, *relayCaptureCodec) {
	t.Helper()
	codec := &relayCaptureCodec{}
	raw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := udp.NewServerPacketConn(raw, codec)
	if err != nil {
		raw.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return NewHub(), conn, codec
}

func relayFrame(sequence uint32) protocol.VoiceBundleFrame {
	return protocol.VoiceBundleFrame{Sequence: sequence, Payload: []byte{byte(sequence)}}
}

func relayEntry(sender uint64, deadline time.Time, primary bool, payload int) voiceRelayEntry {
	return voiceRelayEntry{
		group: protocol.VoiceRelayGroup{SenderID: sender, SourceEpoch: 1, Frames: []protocol.VoiceBundleFrame{
			{Sequence: 1, Payload: make([]byte, payload)},
		}},
		deadline: deadline, primary: primary,
	}
}

func batchSenders(packet voiceRelayDatagram) []uint64 {
	senders := make([]uint64, 0, packet.count)
	for _, entry := range packet.entries[:packet.count] {
		senders = append(senders, entry.group.SenderID)
	}
	return senders
}

func equalSenders(got []uint64, want ...uint64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestRelayBatchPacksSourcesInOrderAndWithinLimits(t *testing.T) {
	recipient := voiceRecipient{id: 1, epoch: 1}
	deadline := time.Now().Add(time.Second)
	batch := voiceRelayBatch{outputs: map[voiceRecipient][]voiceRelayDatagram{}}
	for _, sender := range []uint64{2, 3, 2, 3, 4, 5, 6, 7} {
		batch.add(recipient, relayEntry(sender, deadline, true, 1))
	}
	packets := batch.outputs[recipient]
	// A source's next group must follow its previous datagram; up to four
	// different sources share one datagram.
	if len(packets) != 2 || !equalSenders(batchSenders(packets[0]), 2, 3, 4, 5) ||
		!equalSenders(batchSenders(packets[1]), 2, 3, 6, 7) {
		t.Fatalf("packets = %v %v", batchSenders(packets[0]), batchSenders(packets[1]))
	}

	sized := voiceRelayBatch{outputs: map[voiceRecipient][]voiceRelayDatagram{}}
	sized.add(recipient, relayEntry(2, deadline, true, protocol.MaxVoiceFrameSize))
	sized.add(recipient, relayEntry(3, deadline, true, 1))
	// A lone group is sent as VoiceBundleV2, so only shared datagrams obey the
	// relay header size.
	if packets := sized.outputs[recipient]; len(packets) != 2 || packets[0].count != 1 || packets[1].count != 1 {
		t.Fatalf("oversized group shared a datagram: %d packets", len(packets))
	}
}

func TestRelayQueueEvictsOldestWhenFull(t *testing.T) {
	q := voiceRelayQueue{ready: make(chan struct{}, 1)}
	for sender := uint64(1); sender <= voiceRelayQueueSize; sender++ {
		if evicted := q.push(voiceRelayJob{senderID: sender}); evicted.senderID != 0 {
			t.Fatalf("job %d evicted %d before the queue was full", sender, evicted.senderID)
		}
	}
	if evicted := q.push(voiceRelayJob{senderID: voiceRelayQueueSize + 1}); evicted.senderID != 1 {
		t.Fatalf("evicted = %d, want the oldest job", evicted.senderID)
	}
	if next, ok := q.pop(); !ok || next.senderID != 2 {
		t.Fatalf("pop = %d %v, want job 2", next.senderID, ok)
	}
	if q.stats.enqueued.jobs != voiceRelayQueueSize+1 || q.stats.evicted.jobs != 1 || q.count != voiceRelayQueueSize-1 {
		t.Fatalf("stats = %+v count=%d", q.stats, q.count)
	}
}

func TestRelayCollectWaitsOnlyForConcurrentSpeakers(t *testing.T) {
	deadline := time.Now().Add(voiceRelayMaxAge)
	q := voiceRelayQueue{ready: make(chan struct{}, 1)}
	q.push(voiceRelayJob{senderID: 2, deadline: deadline})
	if jobs := q.collect(context.Background(), voiceRelayJob{senderID: 1, deadline: deadline}); len(jobs) != 1 || q.count != 1 {
		t.Fatalf("single speaker collected %d jobs, %d left queued", len(jobs), q.count)
	}

	for sender := uint64(3); sender <= 6; sender++ {
		q.push(voiceRelayJob{senderID: sender, deadline: deadline})
	}
	jobs := q.collect(context.Background(), voiceRelayJob{senderID: 1, deadline: deadline, concurrent: true})
	if len(jobs) != voiceRelayBatchSize || jobs[0].senderID != 1 || jobs[1].senderID != 2 || q.count != 2 {
		t.Fatalf("concurrent speaker collected %d jobs, %d left queued", len(jobs), q.count)
	}

	// No time is left before the send reserve: nothing is waited for.
	late := time.Now().Add(voiceRelaySendReserve / 2)
	started := time.Now()
	if jobs := q.collect(context.Background(), voiceRelayJob{senderID: 1, deadline: late, concurrent: true}); len(jobs) != 3 {
		t.Fatalf("late job collected %d jobs, want the queued ones only", len(jobs))
	}
	if waited := time.Since(started); waited >= voiceRelayBatchDelay {
		t.Fatalf("late job waited %v", waited)
	}
}

func TestPrepareVoiceRelayMarksConcurrentSpeakers(t *testing.T) {
	h := NewHub()
	one, two := joinedVoiceSession(t, h, "one"), joinedVoiceSession(t, h, "two")
	now := time.Now()
	prepare := func(s Session, datagram uint32, received time.Time) voiceRelayJob {
		t.Helper()
		job, err := prepareVoiceRelay(h, upstreamMedia(t, s, datagram, relayFrame(datagram)), s.Addr, received, nil)
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	if prepare(one, 1, now).concurrent {
		t.Fatal("the only speaker was marked concurrent")
	}
	if !prepare(two, 1, now.Add(10*time.Millisecond)).concurrent {
		t.Fatal("second recent speaker was not marked concurrent")
	}
	if prepare(two, 2, now.Add(voiceRelayMaxAge+time.Millisecond)).concurrent {
		t.Fatal("a speaker silent for the relay age counted as concurrent")
	}
	prepare(one, 2, now.Add(voiceRelayMaxAge+2*time.Millisecond))
	if err := h.SetAudioState(one.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if prepare(two, 3, now.Add(voiceRelayMaxAge+3*time.Millisecond)).concurrent {
		t.Fatal("a muted speaker counted as concurrent")
	}
}

func TestRelayBatchSendsRepairsAsFirstDeliveries(t *testing.T) {
	h, conn, codec := relayServerFixture(t)
	one, two, listener := joinedVoiceSession(t, h, "one"), joinedVoiceSession(t, h, "two"), joinedVoiceSession(t, h, "listener")
	ackMediaState(t, h, listener.ID)
	listener, _ = h.Get(listener.ID)
	now := time.Now()
	var jobs []voiceRelayJob
	for _, s := range []Session{one, two} {
		job, err := prepareVoiceRelay(h, upstreamMedia(t, s, 1, relayFrame(2), relayFrame(3), relayFrame(4)), s.Addr, now, nil)
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job)
	}
	batch := voiceRelayBatch{outputs: map[voiceRecipient][]voiceRelayDatagram{}}
	for _, job := range jobs {
		if err := job.send(conn, h, nil, &batch); err != nil {
			t.Fatal(err)
		}
	}
	if err := batch.send(conn, h, nil); err != nil {
		t.Fatal(err)
	}

	var got []relayWrite
	for _, write := range codec.writes {
		if write.recipient == listener.ID {
			got = append(got, write)
		}
	}
	// Primary 4 and repairs 3, 2 per source; each step mixes both sources.
	if len(got) != 3 || batch.mixedDatagrams != 3 || batch.groups != 6 {
		t.Fatalf("writes=%d mixed=%d groups=%d", len(got), batch.mixedDatagrams, batch.groups)
	}
	for i, write := range got {
		epoch, groups, err := protocol.DecodeVoiceRelayPacket(write.packet)
		if err != nil || epoch != listener.ReceiverEpoch || write.packet.Sequence != uint32(i+1) || len(groups) != 2 {
			t.Fatalf("datagram %d: epoch=%d seq=%d groups=%d err=%v", i, epoch, write.packet.Sequence, len(groups), err)
		}
		for _, group := range groups {
			if len(group.Frames) != 1 || group.Frames[0].Sequence != uint32(4-i) || group.RedundantMask != 0 {
				t.Fatalf("datagram %d group = %+v, want one non-redundant frame %d", i, group, 4-i)
			}
		}
	}
}

func TestSendRelayDatagramAccountsExpiredGroups(t *testing.T) {
	h, conn, codec := relayServerFixture(t)
	one, two, listener := joinedVoiceSession(t, h, "one"), joinedVoiceSession(t, h, "two"), joinedVoiceSession(t, h, "listener")
	ackMediaState(t, h, listener.ID)
	listener, _ = h.Get(listener.ID)
	one, _ = h.Get(one.ID)
	two, _ = h.Get(two.ID)
	target := voiceRecipient{id: listener.ID, epoch: listener.ReceiverEpoch}
	entry := func(s Session, deadline time.Time, primary bool) voiceRelayEntry {
		return voiceRelayEntry{group: protocol.VoiceRelayGroup{SenderID: s.ID, SourceEpoch: s.SourceEpoch,
			Frames: []protocol.VoiceBundleFrame{relayFrame(1)}}, deadline: deadline, primary: primary}
	}
	past, future := time.Now().Add(-time.Millisecond), time.Now().Add(time.Second)

	var expiries voiceRelayWriteExpiries
	groups, err := h.sendRelayDatagram(conn, target, []voiceRelayEntry{entry(one, past, true), entry(two, future, false)}, &expiries)
	if err != nil || groups != 1 || expiries != (voiceRelayWriteExpiries{primary: 1}) {
		t.Fatalf("groups=%d expiries=%+v err=%v", groups, expiries, err)
	}
	if len(codec.writes) != 1 || codec.writes[0].packet.Type != protocol.PacketVoiceBundleV2 || codec.writes[0].packet.SessionID != two.ID {
		t.Fatalf("writes = %+v, want one bundle from the fresh source", codec.writes)
	}

	expiries = voiceRelayWriteExpiries{}
	groups, err = h.sendRelayDatagram(conn, target, []voiceRelayEntry{entry(one, past, true), entry(two, past, false)}, &expiries)
	if err != nil || groups != 0 || expiries != (voiceRelayWriteExpiries{primary: 1, repair: 1}) || len(codec.writes) != 1 {
		t.Fatalf("groups=%d expiries=%+v writes=%d err=%v", groups, expiries, len(codec.writes), err)
	}
}
