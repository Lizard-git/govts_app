package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"uniclog.io/sonoryx/internal/audio"
)

func loadPCM(path string) ([]int16, error) {
	config := audio.DefaultCodecConfig()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read PCM: %w", err)
		}
		if len(data) >= 4 && string(data[:4]) == "RIFF" {
			return nil, fmt.Errorf("%s is a WAV file; -pcm requires raw S16LE samples", path)
		}
		if len(data)%2 != 0 || len(data)/2 < config.SamplesPerFrame {
			return nil, fmt.Errorf("%s must contain at least one full frame of S16LE samples", path)
		}
		samples := make([]int16, len(data)/2)
		for i := range samples {
			samples[i] = int16(binary.LittleEndian.Uint16(data[2*i:]))
		}
		return samples, nil
	}

	// This periodic signal gives every bot reproducible, non-silent input.
	samples := make([]int16, 2*config.SampleRate)
	for i := range samples {
		seconds := float64(i) / float64(config.SampleRate)
		phase := 2 * math.Pi * seconds
		envelope := 0.6 + 0.3*math.Sin(3*phase)
		samples[i] = int16(envelope * (3600*math.Sin(170*phase) + 1800*math.Sin(340*phase) + 900*math.Sin(510*phase)))
	}
	return samples, nil
}

type botAudio struct {
	samples []int16
	offset  int
	start   <-chan struct{}

	captureFrames atomic.Uint64
	missedFrames  atomic.Uint64
	playedSamples atomic.Uint64
}

func (a *botAudio) NewSession() audio.Session { return a }

func (a *botAudio) OpenRecorder(config audio.CodecConfig) (audio.Recorder, error) {
	return &pcmRecorder{
		source: a,
		done:   make(chan struct{}),
		period: time.Second * time.Duration(config.SamplesPerFrame) / time.Duration(config.SampleRate),
		offset: a.offset,
	}, nil
}

func (a *botAudio) OpenPlayer(audio.CodecConfig) (audio.DeafenPlayer, error) {
	return &pcmSink{samples: &a.playedSamples}, nil
}

type pcmRecorder struct {
	source *botAudio
	done   chan struct{}
	close  sync.Once
	period time.Duration
	next   time.Time
	offset int
}

func (r *pcmRecorder) Read(dst []int16) (int, error) {
	if len(r.source.samples) == 0 {
		<-r.done
		return 0, io.EOF
	}
	select {
	case <-r.done:
		return 0, io.EOF
	case <-r.source.start:
	}
	if r.next.IsZero() {
		r.next = time.Now().Add(r.period)
	}
	timer := time.NewTimer(time.Until(r.next))
	defer timer.Stop()
	select {
	case <-r.done:
		return 0, io.EOF
	case <-timer.C:
	}
	if missed := time.Since(r.next) / r.period; missed > 0 {
		r.source.missedFrames.Add(uint64(missed))
		r.next = r.next.Add(missed * r.period)
		r.offset = (r.offset + int(missed)*len(dst)) % len(r.source.samples)
	}
	r.next = r.next.Add(r.period)
	for i := 0; i < len(dst); {
		n := copy(dst[i:], r.source.samples[r.offset:])
		i += n
		r.offset = (r.offset + n) % len(r.source.samples)
	}
	r.source.captureFrames.Add(1)
	return len(dst), nil
}

func (r *pcmRecorder) Close() error {
	r.close.Do(func() { close(r.done) })
	return nil
}

type pcmSink struct{ samples *atomic.Uint64 }

func (p *pcmSink) Write(samples []int16) error {
	p.samples.Add(uint64(len(samples)))
	return nil
}

func (p *pcmSink) Close() error           { return nil }
func (p *pcmSink) SetDeafened(bool) error { return nil }
