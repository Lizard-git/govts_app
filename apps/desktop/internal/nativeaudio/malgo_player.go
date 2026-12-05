package nativeaudio

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
	"uniclog.io/sonoryx/internal/audio"

	"github.com/gen2brain/malgo"
)

type MalgoPlayer struct {
	context *malgo.AllocatedContext
	device  *malgo.Device
	buffer  *playbackBuffer

	mu       sync.Mutex
	closed   bool
	deafened bool

	bytesPerMS      int
	overflowBytes   int
	overflowLogged  time.Time
	overflowStarted time.Time

	// lastCallback is the UnixNano of the device's last data pull.
	lastCallback *atomic.Int64
	// ticks receives one value per codec frame the device consumed.
	ticks chan struct{}
	// clocking gates the ticks: during a device switch only the player that
	// will play the next frames paces the pipeline, never both.
	clocking *atomic.Bool
}

// playbackOverflowLogInterval keeps a steady clock drift to one line per window.
const playbackOverflowLogInterval = 10 * time.Second

// The output queue holds at most playbackLimitFrames mixer frames (100 ms). An
// overflow cuts it back to playbackTargetFrames (40 ms, or the lead if that is
// longer) at once, so a stall followed by a burst costs one spliced jump.
// playbackFadeTenthMS (2.5 ms) is the length of the ramps on underrun and
// resume and the crossfade across that cut.
const (
	playbackLimitFrames  = 5
	playbackTargetFrames = 2
	playbackFadeTenthMS  = 25
)

// playoutTickBuffer holds device ticks the pipeline has not taken yet. A
// device that reads several frames per period sends that many at once.
const playoutTickBuffer = 8

func NewMalgoPlayer(config audio.CodecConfig, deviceID string) (*MalgoPlayer, error) {
	return newMalgoPlayer(config, deviceID, make(chan struct{}, playoutTickBuffer), true)
}

// newMalgoPlayer opens a player that sends its device ticks to ticks, which a
// SwitchablePlayer keeps across device changes. A player opened without
// clocking stays silent on ticks until setClocking hands it the clock.
func newMalgoPlayer(config audio.CodecConfig, deviceID string, ticks chan struct{}, clocking bool) (*MalgoPlayer, error) {
	frameBytes := config.SamplesPerFrame * config.Channels * 2
	buffer := &playbackBuffer{
		limit:   frameBytes * playbackLimitFrames,
		target:  frameBytes * playbackTargetFrames,
		fade:    config.SampleRate * playbackFadeTenthMS / 10000 * config.Channels * 2,
		frame:   frameBytes,
		sample:  config.Channels * 2,
		starved: true,
	}
	lastCallback := &atomic.Int64{}
	clock := &atomic.Bool{}
	clock.Store(clocking)
	callbacks := malgo.DeviceCallbacks{Data: playbackCallback(buffer, lastCallback, clock, ticks)}
	context, device, _, err := openMalgoStream(malgo.Playback, config, deviceID, callbacks)
	if err != nil {
		return nil, err
	}
	return &MalgoPlayer{context: context, device: device, buffer: buffer, bytesPerMS: config.SampleRate * config.Channels * 2 / 1000, lastCallback: lastCallback, ticks: ticks, clocking: clock}, nil
}

// playbackCallback fills the device output and, while clock is set, sends one
// tick per codec frame the device consumed. A full ticks channel drops the
// tick rather than block the audio thread.
func playbackCallback(buffer *playbackBuffer, lastCallback *atomic.Int64, clock *atomic.Bool, ticks chan<- struct{}) func(output, _ []byte, _ uint32) {
	return func(output, _ []byte, _ uint32) {
		consumed := buffer.read(output)
		lastCallback.Store(time.Now().UnixNano())
		if !clock.Load() {
			return
		}
		for range consumed {
			select {
			case ticks <- struct{}{}:
			default:
			}
		}
	}
}

// PlayoutTicks implements audio.PlayoutClock.
func (p *MalgoPlayer) PlayoutTicks() <-chan struct{} {
	return p.ticks
}

// setClocking starts or stops this player's device ticks.
func (p *MalgoPlayer) setClocking(value bool) {
	p.clocking.Store(value)
}

func (p *MalgoPlayer) PlaybackStats() (time.Duration, time.Duration) {
	var buffered time.Duration
	if p.bytesPerMS > 0 {
		buffered = time.Duration(p.buffer.len()/p.bytesPerMS) * time.Millisecond
	}
	sinceCallback := time.Duration(-1)
	if last := p.lastCallback.Load(); last != 0 {
		sinceCallback = time.Since(time.Unix(0, last))
	}
	return buffered, sinceCallback
}

func (p *MalgoPlayer) Write(samples []int16) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return io.ErrClosedPipe
	}
	if !p.deafened {
		if dropped := p.buffer.push(audio.PCMBytes(samples)); dropped > 0 && audio.SoundLogEnabled() {
			p.recordOverflow(dropped)
		}
	}
	return nil
}

// recordOverflow logs audio the device did not take in time. Voice and app
// sounds are cut here when the output consumes slower than the 20 ms mixer.
func (p *MalgoPlayer) recordOverflow(dropped int) {
	now := time.Now()
	if p.overflowBytes == 0 {
		p.overflowStarted = now
	}
	p.overflowBytes += dropped
	if now.Sub(p.overflowLogged) < playbackOverflowLogInterval {
		return
	}
	droppedMS := 0
	if p.bytesPerMS > 0 {
		droppedMS = p.overflowBytes / p.bytesPerMS
	}
	audio.SoundLogf("playback buffer overflow: dropped_ms=%d window=%s", droppedMS, now.Sub(p.overflowStarted).Round(time.Millisecond))
	p.overflowBytes = 0
	p.overflowLogged = now
}

func (p *MalgoPlayer) SetDeafened(value bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return io.ErrClosedPipe
	}
	p.deafened = value
	if value {
		p.buffer.clear()
	}
	return nil
}

func (p *MalgoPlayer) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	p.clocking.Store(false)
	p.buffer.clear()
	var stopErr, contextErr error
	if p.device != nil {
		if err := p.device.Stop(); err != nil {
			stopErr = fmt.Errorf("stop playback device: %w", err)
		}
		p.device.Uninit()
	}
	if p.context != nil {
		if err := p.context.Uninit(); err != nil {
			contextErr = fmt.Errorf("uninitialize playback context: %w", err)
		}
		p.context.Free()
	}
	return errors.Join(stopErr, contextErr)
}

var _ audio.DeafenPlayer = (*MalgoPlayer)(nil)
