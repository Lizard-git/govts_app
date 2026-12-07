package client

import (
	"context"
	"errors"
	"math/bits"
	"net"
	"time"

	"uniclog.io/sonoryx/internal/audio"
	"uniclog.io/sonoryx/internal/logging"
	"uniclog.io/sonoryx/internal/protocol"
	"uniclog.io/sonoryx/internal/transport/udp"
)

const receivePollInterval = 500 * time.Millisecond

func ReceiveLoop(
	ctx context.Context,
	conn *udp.ClientPacketConn,
	encodedCh chan<- audio.MediaFrame,
	controlCh chan<- protocol.VoicePacket,
	states ...*State,
) error {
	defer close(encodedCh)
	defer close(controlCh)
	rejected := logging.NewFailures("client_udp_decode")
	defer rejected.Close()

	var state *State
	var generation uint64
	if len(states) > 0 {
		state = states[0]
		if state != nil {
			generation, _ = state.SessionIdentity()
		}
	}
	for {
		if err := conn.SetReadDeadline(time.Now().Add(receivePollInterval)); err != nil {
			return err
		}

		packet, err := conn.ReceivePacket()
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				select {
				case <-ctx.Done():
					return ctx.Err()
				default:
					continue
				}
			}
			if errors.Is(err, protocol.ErrRejectedDatagram) {
				if state != nil {
					state.RecordVoiceProtocolDrop(generation)
				}
				rejected.RecordKind(protocol.DatagramFailureReason(err), err, conn.RemoteAddr())
				continue
			}
			return err
		}

		switch packet.Type {
		case protocol.PacketVoice, protocol.PacketVoiceBundle:
			// Reserved v1 IDs are never interpreted as audio.
			continue
		case protocol.PacketVoiceBundleV2:
			bundle, err := protocol.DecodeVoiceBundleV2Packet(packet, false)
			if err != nil {
				if state != nil {
					state.RecordVoiceProtocolDrop(generation)
				}
				rejected.RecordKind("malformed_packet", err, conn.RemoteAddr())
				continue
			}
			if state == nil {
				continue
			}
			current, _ := state.SessionIdentity()
			if current != generation {
				continue
			}
			// One transport stream spans all speakers; frame sequences are independent.
			state.RecordVoiceDatagram(generation, bundle.DatagramSequence, byte(len(bundle.Frames)))
			group := protocol.VoiceRelayGroup{SenderID: packet.SessionID, SourceEpoch: bundle.SourceEpoch,
				Frames: bundle.Frames, RedundantMask: byte(1<<(len(bundle.Frames)-1)) - 1}
			if err := receiveVoiceGroup(ctx, encodedCh, state, generation, bundle.DatagramSequence, bundle.ReceiverEpoch, group, time.Now()); err != nil {
				return err
			}
		case protocol.PacketVoiceRelay:
			receiverEpoch, groups, err := protocol.DecodeVoiceRelayPacket(packet)
			if err != nil {
				if state != nil {
					state.RecordVoiceProtocolDrop(generation)
				}
				rejected.RecordKind("malformed_packet", err, conn.RemoteAddr())
				continue
			}
			if state == nil {
				continue
			}
			current, id := state.SessionIdentity()
			if current != generation || id != packet.SessionID {
				continue
			}
			var largestGroup, copies byte
			for _, group := range groups {
				largestGroup = max(largestGroup, byte(len(group.Frames)))
				copies += byte(bits.OnesCount8(group.RedundantMask))
			}
			state.recordVoiceDatagram(generation, packet.Sequence, copies, largestGroup)
			arrival := time.Now()
			for _, group := range groups {
				if err := receiveVoiceGroup(ctx, encodedCh, state, generation, packet.Sequence, receiverEpoch, group, arrival); err != nil {
					return err
				}
			}

		default:
			select {
			case controlCh <- packet:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

func receiveVoiceGroup(ctx context.Context, out chan<- audio.MediaFrame, state *State, generation uint64, sequence, receiverEpoch uint32, group protocol.VoiceRelayGroup, arrival time.Time) error {
	if !state.VoiceBundleAllowed(generation, group.SenderID, protocol.VoiceBundleV2{
		DatagramSequence: sequence, SourceEpoch: group.SourceEpoch, ReceiverEpoch: receiverEpoch,
	}) {
		state.RequestVoiceResync(generation)
		return nil
	}
	identity := audio.VoiceIdentity{Generation: generation, SourceEpoch: group.SourceEpoch, ReceiverEpoch: receiverEpoch}
	batch := make([]audio.MediaFrame, 0, len(group.Frames))
	for i, frame := range group.Frames {
		batch = append(batch, audio.MediaFrame{DatagramSequence: sequence, ArrivedAt: arrival,
			Redundant: group.RedundantMask&(1<<i) != 0, Voice: identity, SenderID: group.SenderID,
			Sequence: frame.Sequence, Data: frame.Payload, Duration: frameDuration})
	}
	if len(batch) == 1 {
		return sendMediaFrame(ctx, out, batch[0])
	}
	return sendMediaFrame(ctx, out, audio.MediaFrame{Batch: batch})
}

func sendMediaFrame(
	ctx context.Context,
	encodedCh chan<- audio.MediaFrame,
	frame audio.MediaFrame,
) error {
	select {
	case encodedCh <- frame:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
