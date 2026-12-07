package client

import (
	"context"
	"testing"
	"time"

	"uniclog.io/sonoryx/internal/audio"
	"uniclog.io/sonoryx/internal/protocol"
)

func TestReceiveVoiceGroupMarksOnlyMaskedFramesRedundant(t *testing.T) {
	s, p := voiceClientFixture()
	if err := s.installVoiceState(s.Generation(), p, nil); err != nil {
		t.Fatal(err)
	}
	out := make(chan audio.MediaFrame, 4)
	frames := []protocol.VoiceBundleFrame{{Sequence: 4, Payload: []byte{4}}, {Sequence: 5, Payload: []byte{5}}}
	receive := func(sequence uint32, group protocol.VoiceRelayGroup) {
		t.Helper()
		if err := receiveVoiceGroup(context.Background(), out, s, s.Generation(), sequence, 1, group, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	receive(1, protocol.VoiceRelayGroup{SenderID: 8, SourceEpoch: 1, RedundantMask: 0b01, Frames: frames})
	batch := (<-out).Batch
	if len(batch) != 2 || !batch[0].Redundant || batch[1].Redundant || batch[0].SenderID != 8 || batch[1].DatagramSequence != 1 {
		t.Fatalf("primary batch = %+v", batch)
	}

	// A repair is a first delivery even inside a mixed datagram.
	receive(2, protocol.VoiceRelayGroup{SenderID: 8, SourceEpoch: 1, Frames: frames[:1]})
	if frame := <-out; frame.Batch != nil || frame.Redundant || frame.Sequence != 4 || frame.Voice.ReceiverEpoch != 1 {
		t.Fatalf("repair frame = %+v", frame)
	}

	// Groups from unknown or stale sources are dropped without failing the datagram.
	receive(3, protocol.VoiceRelayGroup{SenderID: 6, SourceEpoch: 1, Frames: frames[:1]})
	receive(4, protocol.VoiceRelayGroup{SenderID: 8, SourceEpoch: 2, Frames: frames[:1]})
	select {
	case frame := <-out:
		t.Fatalf("rejected group delivered %+v", frame)
	default:
	}
}
