package voice

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"time"

	"uniclog.io/sonoryx/internal/protocol"
	"uniclog.io/sonoryx/internal/transport/udp"
	"uniclog.io/sonoryx/internal/voiceflow"
)

const voiceRelayMaxAge = 40 * time.Millisecond

type voiceRecipient struct {
	id    uint64
	epoch uint32
}

type voiceRelayJob struct {
	senderID    uint64
	senderAddr  *net.UDPAddr
	sourceEpoch uint32
	queuedAt    time.Time
	deadline    time.Time
	recipients  []voiceRecipient
	// concurrent reports another recent unmuted speaker in the channel, the
	// only case where waiting to combine sources can save datagrams.
	concurrent bool
	primary    []protocol.VoiceBundleFrame
	added      []protocol.VoiceBundleFrame
	timing     *voiceTimingSample
}

func prepareVoiceRelay(h *Hub, packet protocol.VoicePacket, addr *net.UDPAddr, received time.Time, timing *voiceTimingSample) (voiceRelayJob, error) {
	if err := ValidateSessionAddr(h, packet.SessionID, addr); err != nil {
		return voiceRelayJob{}, err
	}
	b, err := protocol.DecodeVoiceBundleV2Packet(packet, true)
	if err != nil {
		return voiceRelayJob{}, err
	}
	// Transport reception is recorded before mute/epoch policy decisions.
	h.RecordVoicePacket(packet.SessionID, b.DatagramSequence)
	waitStarted := timing.begin()
	h.mu.Lock()
	if timing != nil {
		timing.hubWait += time.Since(waitStarted)
	}
	sender := h.sessions[packet.SessionID]
	if sender == nil {
		h.mu.Unlock()
		return voiceRelayJob{}, ErrSessionNotFound
	}
	flow := h.voiceEndpointLocked(sender, time.Now())
	flow.Receive(b.DatagramSequence, time.Now())
	flow.ReceivedFrames(byte(len(b.Frames)))
	if sender.Muted || sender.ChannelID == 0 || sender.SourceEpoch != b.SourceEpoch {
		h.mu.Unlock()
		return voiceRelayJob{}, nil
	}
	sender.LastSeen = time.Now()
	if sender.voiceFrames == nil {
		sender.voiceFrames = &voiceflow.Window{}
	}
	now := time.Now()
	lateBefore := sender.voiceFrames.Late
	added, err := sender.voiceFrames.Accept(b.Frames, now)
	if err != nil {
		flow.ProtocolDrop()
		h.mu.Unlock()
		return voiceRelayJob{}, fmt.Errorf("%w: %v", protocol.ErrInvalidVoiceBundle, err)
	}
	if sender.voiceFrames.Late > lateBefore {
		flow.Frame(b.DatagramSequence, 1, uint32(sender.voiceFrames.Late-lateBefore))
	}
	for _, f := range added {
		if f.Sequence != packet.Sequence {
			flow.Frame(b.DatagramSequence, 0, 1)
		}
	}
	if len(added) == 0 {
		h.mu.Unlock()
		return voiceRelayJob{}, nil
	}
	var groups [][]protocol.VoiceBundleFrame
	covered := make(map[uint32]bool)
	count := 1
	if h.voiceBundles {
		count = 3
	}
	for i := len(added) - 1; i >= 0; i-- {
		if covered[added[i].Sequence] {
			continue
		}
		frames := []protocol.VoiceBundleFrame{added[i]}
		// Newly restored candidates take the available slots before routine copies.
		for j := i - 1; j >= 0 && len(frames) < count; j-- {
			candidate := append([]protocol.VoiceBundleFrame{added[j]}, frames...)
			if protocol.VoiceBundleV2Size(candidate) <= protocol.MaxPayloadSize {
				frames = candidate
			}
		}
		for _, f := range sender.voiceFrames.ForFrame(added[i], count, now) {
			if len(frames) >= count {
				break
			}
			exists := false
			for _, old := range frames {
				if old.Sequence == f.Sequence {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			candidate := append(append([]protocol.VoiceBundleFrame(nil), frames...), f)
			if protocol.VoiceBundleV2Size(candidate) <= protocol.MaxPayloadSize {
				frames = candidate
			}
		}
		sort.Slice(frames, func(i, j int) bool { return int32(frames[i].Sequence-frames[j].Sequence) < 0 })
		if len(groups) > 0 {
			frames = []protocol.VoiceBundleFrame{added[i]}
		} // repair without redundant bytes
		for _, frame := range frames {
			covered[frame.Sequence] = true
		}
		groups = append(groups, frames)
	}
	sender.lastVoiceAt = received
	var recipients []voiceRecipient
	concurrent := false
	for id, s := range h.sessions {
		if id == sender.ID || s.ChannelID != sender.ChannelID {
			continue
		}
		if !s.Muted && received.Sub(s.lastVoiceAt) < voiceRelayMaxAge {
			concurrent = true
		}
		if !s.Deafened && s.voiceControl != nil {
			recipients = append(recipients, voiceRecipient{id: id, epoch: s.ReceiverEpoch})
		}
	}
	h.mu.Unlock()
	if timing != nil {
		timing.recipients = len(recipients)
	}
	return voiceRelayJob{
		senderID: packet.SessionID, senderAddr: addr, sourceEpoch: b.SourceEpoch, deadline: received.Add(voiceRelayMaxAge),
		recipients: recipients, concurrent: concurrent, primary: groups[0], added: added, timing: timing,
	}, nil
}

func (job voiceRelayJob) send(conn *udp.ServerPacketConn, h *Hub, expiries *voiceRelayWriteExpiries, batch *voiceRelayBatch) error {
	timing := job.timing
	fanoutStarted := timing.begin()
	var failures []error
	for _, recipient := range job.recipients {
		covered := make(map[uint32]bool)
		written, err := h.writeVoiceV2(conn, recipient, job.senderID, job.sourceEpoch, job.primary, true, job.deadline, timing, expiries, batch)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		for _, seq := range written {
			covered[seq] = true
		}
		repairs := 0
		for i := len(job.added) - 1; i >= 0 && repairs < 2; i-- {
			if covered[job.added[i].Sequence] {
				continue
			}
			_, err := h.writeVoiceV2(conn, recipient, job.senderID, job.sourceEpoch, job.added[i:i+1], false, job.deadline, timing, expiries, batch)
			repairs++
			if err != nil {
				failures = append(failures, err)
				break
			}
		}
	}
	if timing != nil {
		timing.fanout = time.Since(fanoutStarted)
	}

	return errors.Join(failures...)
}

func (h *Hub) writeVoiceV2(conn *udp.ServerPacketConn, target voiceRecipient, senderID uint64, epoch uint32, frames []protocol.VoiceBundleFrame, primary bool, deadline time.Time, timing *voiceTimingSample, expiries *voiceRelayWriteExpiries, batch *voiceRelayBatch) ([]uint32, error) {
	id := target.id
	waitStarted := timing.begin()
	h.mu.RLock()
	if timing != nil {
		timing.hubWait += time.Since(waitStarted)
	}
	recipient := h.sessions[id]
	var control *voiceControlSession
	if recipient != nil {
		control = recipient.voiceControl
	}
	h.mu.RUnlock()
	if control == nil {
		return nil, nil
	}
	waitStarted = timing.begin()
	control.writeMu.Lock()
	defer control.writeMu.Unlock()
	if timing != nil {
		timing.recipientWait += time.Since(waitStarted)
	}
	waitStarted = timing.begin()
	h.mu.Lock()
	if timing != nil {
		timing.hubWait += time.Since(waitStarted)
	}
	recipient = h.sessions[id]
	sender := h.sessions[senderID]
	if recipient == nil || recipient.voiceControl != control || !voiceRelayReady(recipient, sender, epoch, target.epoch) {
		h.mu.Unlock()
		return nil, nil
	}
	now := time.Now()
	flow := h.voiceEndpointLocked(recipient, now)
	if !now.Before(deadline) {
		expiries.record(primary)
		flow.QueueDrop(now)
		if timing != nil {
			timing.expiredBeforeWrite++
		}
		h.mu.Unlock()
		return nil, nil
	}
	if primary && h.voiceBundles {
		flow.SetGlobalShare(h.voicePool.Share(id, flow.ReserveDemand(), now))
	}
	timely := make([]protocol.VoiceBundleFrame, 0, len(frames))
	for _, f := range frames {
		if sender.voiceFrames != nil && sender.voiceFrames.Timely(f.Sequence, now) {
			timely = append(timely, f)
		}
	}
	if primary && len(timely) > 0 {
		flow.SizeDrops(sender.voiceFrames.SizeDrops(timely[len(timely)-1], flow.FrameCount(now), now))
	}
	frames = flow.Select(timely, primary, now)
	if len(frames) == 0 {
		h.mu.Unlock()
		return nil, nil
	}
	cost := 50 + protocol.VoiceBundleV2Size(frames)
	if primary {
		cost = 0
		for _, f := range frames[:len(frames)-1] {
			cost += 6 + len(f.Payload)
		}
	}
	if cost > 0 && !h.voicePool.Allow(id, cost, now) {
		flow.GlobalDrop(primary, now)
		if primary {
			frames = frames[len(frames)-1:]
		} else {
			h.mu.Unlock()
			return nil, nil
		}
	}
	flow.ActualFrames(byte(len(frames)))
	if batch != nil {
		h.mu.Unlock()
		// Only older frames sent with a primary are copies. A repair is the
		// recipient's first delivery of a frame recovered upstream.
		var mask byte
		if primary {
			mask = byte(1<<(len(frames)-1)) - 1
		}
		batch.add(target, voiceRelayEntry{
			group:    protocol.VoiceRelayGroup{SenderID: senderID, SourceEpoch: epoch, Frames: frames, RedundantMask: mask},
			deadline: deadline, timing: timing, primary: primary,
		})
		return voiceFrameSequences(frames), nil
	}
	control.lastDatagram++
	sequence := control.lastDatagram
	packet, err := protocol.NewVoiceBundleV2Packet(senderID, protocol.VoiceBundleV2{DatagramSequence: sequence, SourceEpoch: epoch, ReceiverEpoch: recipient.ReceiverEpoch, Frames: frames}, false)
	dest := *cloneSession(recipient)
	h.mu.Unlock()
	if err == nil {
		var writeTiming udp.PacketWriteTiming
		var metrics *udp.PacketWriteTiming
		if timing != nil {
			metrics = &writeTiming
		}
		err = conn.WritePacketBeforeIf(dest.ID, dest.Addr, packet, deadline, metrics, func() bool {
			h.mu.RLock()
			defer h.mu.RUnlock()
			current := h.sessions[id]
			return voiceRelayReady(current, h.sessions[senderID], epoch, target.epoch) &&
				current.voiceControl == control && current.Addr != nil && current.Addr.AddrPort() == dest.Addr.AddrPort()
		})
		if errors.Is(err, udp.ErrSendSkipped) {
			// A policy change can invalidate a datagram after its sequence was
			// reserved. It is not a socket failure or congestion signal.
			return nil, nil
		}
		if timing != nil {
			timing.recordWrite(writeTiming, err)
		}
		if errors.Is(err, udp.ErrSendExpired) {
			expiries.record(primary)
			flow.QueueDrop(time.Now())
		}
	}
	flow.Sent(sequence, err == nil, primary, time.Now())
	return voiceFrameSequences(frames), err
}

func voiceFrameSequences(frames []protocol.VoiceBundleFrame) []uint32 {
	written := make([]uint32, 0, len(frames))
	for _, f := range frames {
		written = append(written, f.Sequence)
	}
	return written
}
