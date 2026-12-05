package client

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"

	"uniclog.io/sonoryx/internal/audio"
)

func TestPlayoutClockFollowsDeviceTicks(t *testing.T) {
	start := time.Unix(100, 0)
	clock := newPlayoutClock(start, true)
	// The device decides the pace: a tick is one frame even if it came late.
	if got := clock.advance(start.Add(25 * time.Millisecond)); !got.Equal(start.Add(frameDuration)) {
		t.Fatalf("device tick = %v, want %v", got.Sub(start), frameDuration)
	}
	for _, tc := range []struct{ wall, want time.Duration }{
		{30 * time.Millisecond, 25 * time.Millisecond},
		{125 * time.Millisecond, 40 * time.Millisecond},
		{0, 0},
	} {
		if got := clock.at(start.Add(tc.wall)); !got.Equal(start.Add(tc.want)) {
			t.Fatalf("at(%v) = %v, want %v", tc.wall, got.Sub(start), tc.want)
		}
	}

	timer := newPlayoutClock(start, false)
	wall := start.Add(37 * time.Millisecond)
	if got := timer.advance(wall); !got.Equal(wall) {
		t.Fatalf("timer tick = %v, want wall time", got.Sub(start))
	}
	if got := timer.at(start.Add(time.Second)); !got.Equal(start.Add(time.Second)) {
		t.Fatalf("timer at = %v, want wall time", got.Sub(start))
	}
}

func TestJitterLoopTicksOnDeviceAndFallsBackToTimer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	media := make(chan audio.MediaFrame)
	ordered := make(chan audio.MediaFrame, 8)
	device := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() { done <- JitterLoopWithClock(ctx, media, ordered, DefaultJitterDepth, device) }()

	device <- struct{}{}
	select {
	case frame := <-ordered:
		if !frame.PlayoutTick {
			t.Fatalf("device tick released %+v, want a PlayoutTick marker", frame)
		}
	case <-time.After(playoutDeviceTimeout / 2):
		t.Fatal("device tick did not produce a marker")
	}
	// A device tick holds off the fallback timer for playoutDeviceTimeout.
	select {
	case frame := <-ordered:
		t.Fatalf("unexpected frame %+v before the device timeout", frame)
	case <-time.After(playoutDeviceTimeout / 3):
	}
	select {
	case frame := <-ordered:
		if !frame.PlayoutTick {
			t.Fatalf("fallback released %+v, want a PlayoutTick marker", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("silent device did not fall back to the timer")
	}
	// That fallback tick covered an interval the device has not reported yet:
	// the device tick for it is skipped, the one after it plays.
	device <- struct{}{}
	select {
	case frame := <-ordered:
		t.Fatalf("device tick after a fallback released %+v, want it skipped", frame)
	case <-time.After(playoutDeviceTimeout / 3):
	}
	device <- struct{}{}
	select {
	case frame := <-ordered:
		if !frame.PlayoutTick {
			t.Fatalf("device tick released %+v, want a PlayoutTick marker", frame)
		}
	case <-time.After(playoutDeviceTimeout / 2):
		t.Fatal("device did not take the clock back")
	}

	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("JitterLoopWithClock() = %v, want context.Canceled", err)
	}
}

func TestDecodeLoopForwardsPlayoutTick(t *testing.T) {
	input := make(chan audio.MediaFrame, 2)
	input <- audio.MediaFrame{SenderID: 1, Sequence: 1}
	input <- audio.MediaFrame{PlayoutTick: true}
	close(input)
	output := make(chan audio.MediaPCMFrame, 2)
	calls := 0
	err := DecodeLoop(context.Background(), func() (audio.Decoder, error) {
		return decoderFunc(func([]byte) ([]int16, error) {
			calls++
			return []int16{7}, nil
		}), nil
	}, input, output)
	if err != nil {
		t.Fatal(err)
	}
	var got []audio.MediaPCMFrame
	for frame := range output {
		got = append(got, frame)
	}
	want := []audio.MediaPCMFrame{
		{SenderID: 1, Sequence: 1, Samples: []int16{7}},
		{PlayoutTick: true},
	}
	if !reflect.DeepEqual(got, want) || calls != 1 {
		t.Fatalf("decoded = %+v (decoder calls %d), want %+v and 1 call", got, calls, want)
	}
}

func TestMixLoopMixesOncePerPlayoutTick(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := NewState(9, "alice")
	decoded := make(chan audio.MediaPCMFrame)
	mixed := make(chan audio.PCMFrame, 4)
	go func() { _ = MixLoopWithState(ctx, decoded, mixed, time.Hour, state) }()

	send := func(frame audio.MediaPCMFrame) {
		t.Helper()
		select {
		case decoded <- frame:
		case <-time.After(time.Second):
			t.Fatal("mixer did not take a frame")
		}
	}
	receive := func(want []int16) {
		t.Helper()
		select {
		case frame := <-mixed:
			if !reflect.DeepEqual(frame.Samples, want) {
				t.Fatalf("mixed samples = %v, want %v", frame.Samples, want)
			}
		case <-time.After(time.Second):
			t.Fatal("marker did not produce a mixed frame")
		}
	}

	send(audio.MediaPCMFrame{SenderID: 1, Samples: []int16{100}})
	send(audio.MediaPCMFrame{SenderID: 2, Samples: []int16{20}})
	send(audio.MediaPCMFrame{PlayoutTick: true})
	receive([]int16{120})

	// Without a marker nothing is mixed, however long the frame waits.
	send(audio.MediaPCMFrame{SenderID: 1, Samples: []int16{5}})
	select {
	case frame := <-mixed:
		t.Fatalf("mixed %v before the tick", frame.Samples)
	case <-time.After(50 * time.Millisecond):
	}
	send(audio.MediaPCMFrame{PlayoutTick: true})
	receive([]int16{5})
}

func TestPCMMixerAppliesParticipantGainToTheSum(t *testing.T) {
	mixer := newPCMMixer()
	mixer.Push(audio.MediaPCMFrame{SenderID: 1, Samples: []int16{1000, -1000}, Gain: 2})
	mixer.Push(audio.MediaPCMFrame{SenderID: 2, Samples: []int16{500, 500}})
	frame, ok := mixer.Mix()
	if !ok || !reflect.DeepEqual(frame.Samples, []int16{2500, -1500}) {
		t.Fatalf("Mix() = %v %v, want [2500 -1500]", frame.Samples, ok)
	}
}

func TestPCMMixerLimitsLoudMixWithoutFlatteningIt(t *testing.T) {
	sine := func(frame int) []int16 {
		samples := make([]int16, 960)
		for i := range samples {
			samples[i] = int16(25000 * math.Sin(2*math.Pi*200*float64(frame*960+i)/48000))
		}
		return samples
	}
	mixer := newPCMMixer()
	for frame := 0; frame < 2; frame++ {
		mixer.Push(audio.MediaPCMFrame{SenderID: 1, Samples: sine(frame)})
		mixer.Push(audio.MediaPCMFrame{SenderID: 2, Samples: sine(frame)})
	}
	if _, ok := mixer.Mix(); !ok {
		t.Fatal("first Mix() returned no frame")
	}
	second, ok := mixer.Mix()
	if !ok {
		t.Fatal("second Mix() returned no frame")
	}
	// Once the peak is known the gain holds: the frame is the sum scaled by
	// one factor, not clipped at full scale.
	input := sine(1)
	gain := float64(mixLimitThreshold) / 50000
	for i, sample := range second.Samples {
		if math.Abs(float64(sample)) > mixLimitThreshold {
			t.Fatalf("sample %d = %d exceeds the limiter threshold", i, sample)
		}
		want := 2 * float64(input[i]) * gain
		if math.Abs(float64(sample)-want) > 2 {
			t.Fatalf("sample %d = %d, want %.0f (sum scaled by %.3f)", i, sample, want, gain)
		}
	}
}

func TestPCMMixerLimiterResetsWhenIdle(t *testing.T) {
	mixer := newPCMMixer()
	mixer.Push(audio.MediaPCMFrame{SenderID: 1, Samples: []int16{30000}})
	mixer.Push(audio.MediaPCMFrame{SenderID: 2, Samples: []int16{30000}})
	if frame, ok := mixer.Mix(); !ok || frame.Samples[0] != mixLimitThreshold {
		t.Fatalf("loud Mix() = %v %v, want [%d]", frame.Samples, ok, mixLimitThreshold)
	}
	if _, ok := mixer.Mix(); ok {
		t.Fatal("idle Mix() returned a frame")
	}
	mixer.Push(audio.MediaPCMFrame{SenderID: 1, Samples: []int16{1000}})
	if frame, ok := mixer.Mix(); !ok || frame.Samples[0] != 1000 {
		t.Fatalf("Mix() after idle = %v %v, want [1000] at full gain", frame.Samples, ok)
	}
}

func TestMixLoopFillsTheTickAfterAudioWithSilence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := NewState(9, "alice")
	decoded := make(chan audio.MediaPCMFrame)
	mixed := make(chan audio.PCMFrame, 4)
	go func() { _ = MixLoopWithState(ctx, decoded, mixed, time.Hour, state) }()

	send := func(frame audio.MediaPCMFrame) {
		t.Helper()
		select {
		case decoded <- frame:
		case <-time.After(time.Second):
			t.Fatal("mixer did not take a frame")
		}
	}
	receive := func(want []int16) {
		t.Helper()
		select {
		case frame := <-mixed:
			if !reflect.DeepEqual(frame.Samples, want) {
				t.Fatalf("mixed samples = %v, want %v", frame.Samples, want)
			}
		case <-time.After(time.Second):
			t.Fatal("tick did not produce a mixed frame")
		}
	}

	send(audio.MediaPCMFrame{SenderID: 1, Samples: []int16{100, 100}})
	send(audio.MediaPCMFrame{PlayoutTick: true})
	receive([]int16{100, 100})
	// The first empty tick keeps the output timing with a silent frame.
	send(audio.MediaPCMFrame{PlayoutTick: true})
	receive([]int16{0, 0})
	// Later empty ticks send nothing: the output drains between talkspurts.
	send(audio.MediaPCMFrame{PlayoutTick: true})
	select {
	case frame := <-mixed:
		t.Fatalf("second empty tick mixed %v", frame.Samples)
	case <-time.After(50 * time.Millisecond):
	}
	send(audio.MediaPCMFrame{SenderID: 1, Samples: []int16{7, 7}})
	send(audio.MediaPCMFrame{PlayoutTick: true})
	receive([]int16{7, 7})
}
