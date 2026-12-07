package protocol

import (
	"bytes"
	"errors"
	"testing"
)

func relayGroup(sender uint64, mask byte, sequences ...uint32) VoiceRelayGroup {
	group := VoiceRelayGroup{SenderID: sender, SourceEpoch: 7, RedundantMask: mask}
	for _, sequence := range sequences {
		group.Frames = append(group.Frames, VoiceBundleFrame{Sequence: sequence, Payload: []byte{byte(sender), byte(sequence)}})
	}
	return group
}

func TestVoiceRelayRoundTripKeepsGroupsAndMasks(t *testing.T) {
	groups := []VoiceRelayGroup{relayGroup(2, 0b01, 10, 11), relayGroup(3, 0, 5)}
	packet, err := NewVoiceRelayPacket(1, 99, 4, groups)
	if err != nil {
		t.Fatal(err)
	}
	if packet.Type != PacketVoiceRelay || packet.SessionID != 1 || packet.Sequence != 99 {
		t.Fatalf("header = %+v", packet)
	}
	size := VoiceRelayHeaderSize
	for _, group := range groups {
		size += group.WireSize()
	}
	if len(packet.Payload) != size {
		t.Fatalf("payload = %d B, WireSize sum = %d B", len(packet.Payload), size)
	}
	epoch, decoded, err := DecodeVoiceRelayPacket(packet)
	if err != nil || epoch != 4 || len(decoded) != len(groups) {
		t.Fatalf("decode = %d %+v %v", epoch, decoded, err)
	}
	for i, group := range decoded {
		want := groups[i]
		if group.SenderID != want.SenderID || group.SourceEpoch != want.SourceEpoch || group.RedundantMask != want.RedundantMask || len(group.Frames) != len(want.Frames) {
			t.Fatalf("group %d = %+v, want %+v", i, group, want)
		}
		for j, frame := range group.Frames {
			if frame.Sequence != want.Frames[j].Sequence || !bytes.Equal(frame.Payload, want.Frames[j].Payload) {
				t.Fatalf("group %d frame %d = %+v", i, j, frame)
			}
		}
	}
}

func TestNewVoiceRelayPacketRejectsInvalidGroups(t *testing.T) {
	big := relayGroup(3, 0, 1)
	// Valid as a group on its own, too large next to another source.
	big.Frames[0].Payload = make([]byte, MaxVoiceFrameSize)
	tests := []struct {
		name   string
		epoch  uint32
		groups []VoiceRelayGroup
		want   error
	}{
		{"one group", 4, []VoiceRelayGroup{relayGroup(2, 0, 1)}, ErrInvalidVoiceRelay},
		{"five groups", 4, []VoiceRelayGroup{relayGroup(2, 0, 1), relayGroup(3, 0, 1), relayGroup(4, 0, 1), relayGroup(5, 0, 1), relayGroup(6, 0, 1)}, ErrInvalidVoiceRelay},
		{"zero receiver epoch", 0, []VoiceRelayGroup{relayGroup(2, 0, 1), relayGroup(3, 0, 1)}, ErrInvalidVoiceRelay},
		{"duplicate sender", 4, []VoiceRelayGroup{relayGroup(2, 0, 1), relayGroup(2, 0, 2)}, ErrInvalidVoiceRelay},
		{"recipient as sender", 4, []VoiceRelayGroup{relayGroup(1, 0, 1), relayGroup(3, 0, 1)}, ErrInvalidVoiceRelay},
		{"mask beyond frames", 4, []VoiceRelayGroup{relayGroup(2, 0b10, 1), relayGroup(3, 0, 1)}, ErrInvalidVoiceRelay},
		{"too large", 4, []VoiceRelayGroup{relayGroup(2, 0, 1), big}, ErrPayloadTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewVoiceRelayPacket(1, 1, test.epoch, test.groups); !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestDecodeVoiceRelayPacketRejectsMalformedPayload(t *testing.T) {
	packet, err := NewVoiceRelayPacket(1, 1, 4, []VoiceRelayGroup{relayGroup(2, 0, 1), relayGroup(3, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	corrupt := func(change func([]byte) []byte) VoicePacket {
		copyPacket := packet
		copyPacket.Payload = change(append([]byte(nil), packet.Payload...))
		return copyPacket
	}
	// The second group starts after the header and the first one-frame group.
	second := VoiceRelayHeaderSize + relayGroup(2, 0, 1).WireSize()
	cases := map[string]VoicePacket{
		"trailing byte":    corrupt(func(p []byte) []byte { return append(p, 0) }),
		"truncated":        corrupt(func(p []byte) []byte { return p[:len(p)-1] }),
		"group count one":  corrupt(func(p []byte) []byte { p[4] = 1; return p }),
		"duplicate sender": corrupt(func(p []byte) []byte { p[second+7] = 2; return p }),
		"recipient sender": corrupt(func(p []byte) []byte { p[second+7] = 1; return p }),
		"zero frames":      corrupt(func(p []byte) []byte { p[second+12] = 0; return p }),
		"mask beyond":      corrupt(func(p []byte) []byte { p[second+13] = 0b10; return p }),
		"wrong type":       func() VoicePacket { p := packet; p.Type = PacketVoiceBundleV2; return p }(),
		"request id":       func() VoicePacket { p := packet; p.RequestID = 1; return p }(),
	}
	for name, malformed := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := DecodeVoiceRelayPacket(malformed); !errors.Is(err, ErrInvalidVoiceRelay) {
				t.Fatalf("error = %v, want %v", err, ErrInvalidVoiceRelay)
			}
		})
	}
}
