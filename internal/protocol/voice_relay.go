package protocol

import (
	"encoding/binary"
	"errors"
)

const (
	MaxVoiceRelayGroups  = 4
	VoiceRelayHeaderSize = 5
	voiceRelayGroupSize  = 14
)

var ErrInvalidVoiceRelay = errors.New("invalid downstream voice relay")

// A group keeps one source's timeline and identifies redundant frames by index.
// The recipient's epoch and the transport sequence are shared by all groups.
type VoiceRelayGroup struct {
	SenderID      uint64
	SourceEpoch   uint32
	RedundantMask byte
	Frames        []VoiceBundleFrame
}

func (g VoiceRelayGroup) WireSize() int {
	return voiceRelayGroupSize + VoiceBundleV2Size(g.Frames) - VoiceBundleV2HeaderSize
}

func validateVoiceRelayGroup(g VoiceRelayGroup, recipientID uint64) bool {
	return g.SenderID != 0 && g.SenderID != recipientID &&
		len(g.Frames) <= MaxVoiceBundleV2Frames && g.RedundantMask>>len(g.Frames) == 0 &&
		validateVoiceBundleV2(VoiceBundleV2{SourceEpoch: g.SourceEpoch, Frames: g.Frames}) == nil
}

func NewVoiceRelayPacket(recipientID uint64, sequence, receiverEpoch uint32, groups []VoiceRelayGroup) (VoicePacket, error) {
	if recipientID == 0 || receiverEpoch == 0 || len(groups) < 2 || len(groups) > MaxVoiceRelayGroups {
		return VoicePacket{}, ErrInvalidVoiceRelay
	}
	size := VoiceRelayHeaderSize
	for i, group := range groups {
		if !validateVoiceRelayGroup(group, recipientID) {
			return VoicePacket{}, ErrInvalidVoiceRelay
		}
		for _, previous := range groups[:i] {
			if previous.SenderID == group.SenderID {
				return VoicePacket{}, ErrInvalidVoiceRelay
			}
		}
		size += group.WireSize()
	}
	if size > MaxPayloadSize {
		return VoicePacket{}, ErrPayloadTooLarge
	}
	payload := make([]byte, 0, size)
	payload = binary.BigEndian.AppendUint32(payload, receiverEpoch)
	payload = append(payload, byte(len(groups)))
	for _, group := range groups {
		payload = binary.BigEndian.AppendUint64(payload, group.SenderID)
		payload = binary.BigEndian.AppendUint32(payload, group.SourceEpoch)
		payload = append(payload, byte(len(group.Frames)), group.RedundantMask)
		for _, frame := range group.Frames {
			payload = binary.BigEndian.AppendUint32(payload, frame.Sequence)
			payload = binary.BigEndian.AppendUint16(payload, uint16(len(frame.Payload)))
			payload = append(payload, frame.Payload...)
		}
	}
	return VoicePacket{Type: PacketVoiceRelay, SessionID: recipientID, Sequence: sequence, Payload: payload}, nil
}

func DecodeVoiceRelayPacket(packet VoicePacket) (uint32, []VoiceRelayGroup, error) {
	payload := packet.Payload
	if packet.Type != PacketVoiceRelay || packet.SessionID == 0 || packet.RequestID != 0 ||
		len(payload) < VoiceRelayHeaderSize || len(payload) > MaxPayloadSize {
		return 0, nil, ErrInvalidVoiceRelay
	}
	receiverEpoch := binary.BigEndian.Uint32(payload[:4])
	count := int(payload[4])
	if receiverEpoch == 0 || count < 2 || count > MaxVoiceRelayGroups {
		return 0, nil, ErrInvalidVoiceRelay
	}
	groups := make([]VoiceRelayGroup, 0, count)
	rest := payload[VoiceRelayHeaderSize:]
	for range count {
		if len(rest) < voiceRelayGroupSize {
			return 0, nil, ErrInvalidVoiceRelay
		}
		count := int(rest[12])
		if count == 0 || count > MaxVoiceBundleV2Frames {
			return 0, nil, ErrInvalidVoiceRelay
		}
		group := VoiceRelayGroup{
			SenderID: binary.BigEndian.Uint64(rest[:8]), SourceEpoch: binary.BigEndian.Uint32(rest[8:12]),
			RedundantMask: rest[13], Frames: make([]VoiceBundleFrame, 0, count),
		}
		rest = rest[voiceRelayGroupSize:]
		for range count {
			if len(rest) < voiceBundleFrameSize {
				return 0, nil, ErrInvalidVoiceRelay
			}
			sequence := binary.BigEndian.Uint32(rest[:4])
			size := int(binary.BigEndian.Uint16(rest[4:6]))
			rest = rest[voiceBundleFrameSize:]
			if size == 0 || size > len(rest) {
				return 0, nil, ErrInvalidVoiceRelay
			}
			group.Frames = append(group.Frames, VoiceBundleFrame{Sequence: sequence, Payload: rest[:size]})
			rest = rest[size:]
		}
		if !validateVoiceRelayGroup(group, packet.SessionID) {
			return 0, nil, ErrInvalidVoiceRelay
		}
		for _, previous := range groups {
			if previous.SenderID == group.SenderID {
				return 0, nil, ErrInvalidVoiceRelay
			}
		}
		groups = append(groups, group)
	}
	if len(rest) != 0 {
		return 0, nil, ErrInvalidVoiceRelay
	}
	return receiverEpoch, groups, nil
}
