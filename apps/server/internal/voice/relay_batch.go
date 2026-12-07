package voice

import (
	"errors"
	"time"

	"uniclog.io/sonoryx/internal/protocol"
	"uniclog.io/sonoryx/internal/transport/udp"
)

type voiceRelayEntry struct {
	group    protocol.VoiceRelayGroup
	deadline time.Time
	timing   *voiceTimingSample
	primary  bool
}

type voiceRelayDatagram struct {
	entries [protocol.MaxVoiceRelayGroups]voiceRelayEntry
	count   int
	size    int
}

type voiceRelayBatch struct {
	outputs                map[voiceRecipient][]voiceRelayDatagram
	mixedDatagrams, groups uint64
}

func (b *voiceRelayBatch) add(recipient voiceRecipient, entry voiceRelayEntry) {
	packets := b.outputs[recipient]
	start := 0
	for i := range packets {
		for _, previous := range packets[i].entries[:packets[i].count] {
			if previous.group.SenderID == entry.group.SenderID {
				start = i + 1
				break
			}
		}
	}
	size := entry.group.WireSize()
	for i := start; i < len(packets); i++ {
		packet := &packets[i]
		if packet.count < len(packet.entries) && packet.size+size <= protocol.MaxPayloadSize {
			packet.entries[packet.count] = entry
			packet.count++
			packet.size += size
			return
		}
	}
	b.outputs[recipient] = append(packets, voiceRelayDatagram{
		entries: [protocol.MaxVoiceRelayGroups]voiceRelayEntry{entry}, count: 1,
		size: protocol.VoiceRelayHeaderSize + size,
	})
}

func (b *voiceRelayBatch) send(conn *udp.ServerPacketConn, hub *Hub, expiries *voiceRelayWriteExpiries) error {
	var failures []error
	for recipient, packets := range b.outputs {
		for i := range packets {
			packet := &packets[i]
			groups, err := hub.sendRelayDatagram(conn, recipient, packet.entries[:packet.count], expiries)
			if groups > 1 {
				b.mixedDatagrams++
				b.groups += uint64(groups)
			}
			if err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

// Each recipient has one transport sequence across ordinary and mixed voice
// datagrams. Keep its allocation and writes in order even if a policy change
// invalidates part of the batch and the remaining sources need another attempt.
func (h *Hub) sendRelayDatagram(conn *udp.ServerPacketConn, target voiceRecipient, entries []voiceRelayEntry, expiries *voiceRelayWriteExpiries) (int, error) {
	timing := entries[0].timing
	started := timing.begin()
	if timing != nil {
		defer func() { timing.fanout += time.Since(started) }()
	}
	h.mu.RLock()
	recipient := h.sessions[target.id]
	var control *voiceControlSession
	if recipient != nil {
		control = recipient.voiceControl
	}
	h.mu.RUnlock()
	if control == nil {
		return 0, nil
	}
	control.writeMu.Lock()
	defer control.writeMu.Unlock()

	var failures []error
	for attempts := len(entries) + 1; attempts > 0 && len(entries) > 0; attempts-- {
		h.mu.Lock()
		recipient = h.sessions[target.id]
		if recipient == nil || !recipient.voiceRelay || recipient.voiceControl != control ||
			recipient.ReceiverEpoch != target.epoch || recipient.Addr == nil {
			h.mu.Unlock()
			break
		}
		now := time.Now()
		flow := h.voiceEndpointLocked(recipient, now)
		eligible := entries[:0]
		var groups [protocol.MaxVoiceRelayGroups]protocol.VoiceRelayGroup
		var deadline time.Time
		primary := false
		for _, entry := range entries {
			group := entry.group
			if !voiceRelayReady(recipient, h.sessions[group.SenderID], group.SourceEpoch, target.epoch) {
				continue
			}
			if !now.Before(entry.deadline) {
				flow.QueueDrop(now)
				expiries.record(entry.primary)
				if timing != nil {
					timing.expiredBeforeWrite++
				}
				continue
			}
			if deadline.IsZero() || entry.deadline.Before(deadline) {
				deadline = entry.deadline
			}
			primary = primary || entry.primary
			groups[len(eligible)] = group
			eligible = append(eligible, entry)
		}
		if len(eligible) == 0 {
			h.mu.Unlock()
			break
		}
		entries = eligible
		control.lastDatagram++
		sequence := control.lastDatagram
		addr := cloneUDPAddr(recipient.Addr)
		h.mu.Unlock()

		var packet protocol.VoicePacket
		var err error
		if len(entries) == 1 {
			group := groups[0]
			packet, err = protocol.NewVoiceBundleV2Packet(group.SenderID, protocol.VoiceBundleV2{
				DatagramSequence: sequence, SourceEpoch: group.SourceEpoch, ReceiverEpoch: target.epoch, Frames: group.Frames,
			}, false)
		} else {
			packet, err = protocol.NewVoiceRelayPacket(target.id, sequence, target.epoch, groups[:len(entries)])
		}
		if err != nil {
			flow.Sent(sequence, false, primary, time.Now())
			return 0, errors.Join(append(failures, err)...)
		}
		var writeTiming udp.PacketWriteTiming
		var metrics *udp.PacketWriteTiming
		if timing != nil {
			metrics = &writeTiming
		}
		err = conn.WritePacketBeforeIf(target.id, addr, packet, deadline, metrics, func() bool {
			h.mu.RLock()
			defer h.mu.RUnlock()
			current := h.sessions[target.id]
			if current == nil || current.voiceControl != control || current.Addr == nil || current.Addr.AddrPort() != addr.AddrPort() {
				return false
			}
			for _, group := range groups[:len(entries)] {
				if !voiceRelayReady(current, h.sessions[group.SenderID], group.SourceEpoch, target.epoch) {
					return false
				}
			}
			return true
		})
		if !errors.Is(err, udp.ErrSendSkipped) {
			if timing != nil {
				timing.recordWrite(writeTiming, err)
			}
			flow.Sent(sequence, err == nil, primary, time.Now())
		}
		if err == nil {
			return len(entries), errors.Join(failures...)
		}
		if !errors.Is(err, udp.ErrSendSkipped) {
			failures = append(failures, err)
		}
		if !errors.Is(err, udp.ErrSendSkipped) && !errors.Is(err, udp.ErrSendExpired) {
			break
		}

		// Recheck after waiting for the socket. Retry only when an expired or
		// invalid source can be removed, which bounds retries by group count.
		h.mu.RLock()
		current := h.sessions[target.id]
		now = time.Now()
		retry := false
		for _, entry := range entries {
			if !now.Before(entry.deadline) || !voiceRelayReady(current, h.sessions[entry.group.SenderID], entry.group.SourceEpoch, target.epoch) {
				retry = true
				break
			}
		}
		h.mu.RUnlock()
		if !retry {
			break
		}
	}
	return 0, errors.Join(failures...)
}
