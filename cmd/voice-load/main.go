package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"uniclog.io/sonoryx/internal/clientcore"
	"uniclog.io/sonoryx/internal/domain"
)

const (
	maxSessions = 20
	joinSpacing = 200 * time.Millisecond
)

type options struct {
	server, stateDir, pcmPath, csvPath string
	sessions, speakers                 int
	traceListener                      int
	traceAll                           bool
	channel                            uint64
	duration, startupTimeout           time.Duration
}

type bot struct {
	name, role string
	app        *clientcore.App
	audio      *botAudio
	late       *lateCounter
}

func main() {
	var opts options
	stateDir := filepath.Join("bin", "voice-load")
	configPath := flag.String("config", filepath.Join(stateDir, "config.json"), "shared JSON configuration file")
	flag.StringVar(&opts.server, "server", "", "test server address (required unless set in config)")
	flag.IntVar(&opts.sessions, "sessions", 5, "number of connected clients (1–20)")
	flag.IntVar(&opts.speakers, "speakers", 1, "number of clients sending voice (0–sessions)")
	flag.Uint64Var(&opts.channel, "channel", 0, "target channel ID (0 uses the server default)")
	flag.DurationVar(&opts.duration, "duration", 2*time.Minute, "measurement duration after all clients are ready")
	flag.DurationVar(&opts.startupTimeout, "startup-timeout", 45*time.Second, "time allowed to connect and join all clients")
	flag.StringVar(&opts.stateDir, "state-dir", stateDir, "directory for separate test identities and default CSV output")
	flag.StringVar(&opts.pcmPath, "pcm", "", "optional raw S16LE 48 kHz mono PCM to loop (default: generated signal)")
	flag.StringVar(&opts.csvPath, "csv", "", "output CSV path (default: timestamped file in state-dir)")
	flag.IntVar(&opts.traceListener, "trace-listener", 0, "record software-tick timings for this bot number (0 disables)")
	flag.BoolVar(&opts.traceAll, "trace-all", false, "record software-tick timings for every bot")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected positional arguments (use -help)")
		os.Exit(2)
	}
	if err := applyConfig(*configPath, flag.CommandLine, &opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, opts options) (runErr error) {
	if strings.TrimSpace(opts.server) == "" {
		return errors.New("set server in the config or pass -server")
	}
	if opts.sessions < 1 || opts.sessions > maxSessions {
		return fmt.Errorf("sessions must be between 1 and %d", maxSessions)
	}
	if opts.speakers < 0 || opts.speakers > opts.sessions {
		return errors.New("speakers must be between 0 and sessions")
	}
	if opts.traceListener < 0 || opts.traceListener > opts.sessions {
		return errors.New("-trace-listener must be between 0 and sessions")
	}
	if opts.traceAll && opts.traceListener != 0 {
		return errors.New("choose either -trace-all or -trace-listener")
	}
	if opts.duration <= 0 || opts.startupTimeout <= 0 || strings.TrimSpace(opts.stateDir) == "" {
		return errors.New("-duration and -startup-timeout must be positive and -state-dir must not be empty")
	}
	if _, err := clientcore.ParseServerEndpoint(opts.server); err != nil {
		return err
	}
	var samples []int16
	if opts.speakers > 0 {
		var err error
		samples, err = loadPCM(opts.pcmPath)
		if err != nil {
			return err
		}
	}
	if opts.csvPath == "" {
		opts.csvPath = filepath.Join(opts.stateDir, "stats-"+time.Now().UTC().Format("20060102T150405.000000000Z")+".csv")
	}
	report, err := openCSV(opts.csvPath, statsHeader)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, report.close()) }()
	stem := strings.TrimSuffix(opts.csvPath, filepath.Ext(opts.csvPath))
	latePath := stem + "-late.csv"
	late, err := openCSV(latePath, lateHeader)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, late.close()) }()
	fmt.Fprintf(os.Stderr, "CSV: %s\n", opts.csvPath)
	fmt.Fprintf(os.Stderr, "Late frames CSV: %s\n", latePath)
	var timing *timingReport
	if opts.traceAll || opts.traceListener != 0 {
		path := stem + "-timing.csv"
		report, err := openCSV(path, timingHeader)
		if err != nil {
			return err
		}
		defer func() { runErr = errors.Join(runErr, report.close()) }()
		scope := botName(opts.traceListener)
		capacity := maxTimingRecords
		if opts.traceAll {
			scope = "all bots"
			capacity = maxAllTimingRecords
		}
		timing = &timingReport{csvReport: report, records: make(chan timingRecord, capacity)}
		fmt.Fprintf(os.Stderr, "Playback timing CSV (%s): %s\n", scope, path)
	}

	startAudio := make(chan struct{})
	bots := make([]bot, 0, opts.sessions)
	defer func() { runErr = errors.Join(runErr, closeBots(bots)) }()
	startup, cancel := context.WithTimeout(ctx, opts.startupTimeout)
	defer cancel()
	connect := clientcore.ConnectOptions{Server: opts.server, Password: os.Getenv("SONORYX_VOICE_LOAD_PASSWORD")}
	for i := range opts.sessions {
		if err := startup.Err(); err != nil {
			return fmt.Errorf("start clients: %w", err)
		}
		var observeTiming func(clientcore.VoicePlayoutTiming)
		if opts.traceAll || i+1 == opts.traceListener {
			observeTiming = timing.observer(botName(i + 1))
		}
		b := newBot(opts.stateDir, i+1, i < opts.speakers, samples, startAudio, observeTiming)
		bots = append(bots, b)
		connect.Name = b.name
		if err := b.app.Connect(connect); err != nil {
			return fmt.Errorf("%s: %w", b.name, err)
		}
		if i+1 < opts.sessions {
			if err := wait(startup, joinSpacing); err != nil {
				return fmt.Errorf("start clients: %w", err)
			}
		}
	}
	channel, err := prepareBots(startup, bots, domain.ChannelID(opts.channel))
	if err != nil {
		return err
	}
	cancel()
	fmt.Fprintf(os.Stderr, "Channel %d: %d sessions, %d speakers, recording for %s\n", channel, opts.sessions, opts.speakers, opts.duration)
	close(startAudio)
	return report.measure(ctx, bots, opts.duration, channel, late, timing)
}

func botName(id int) string { return fmt.Sprintf("voice-load-%02d", id) }

func newBot(stateDir string, id int, speaker bool, samples []int16, start <-chan struct{}, observeTiming func(clientcore.VoicePlayoutTiming)) bot {
	name := botName(id)
	b := bot{name: name, role: "listener", audio: &botAudio{start: start}, late: &lateCounter{}}
	if speaker {
		b.role = "speaker"
		b.audio.samples = samples
		b.audio.offset = (id * 7919) % len(samples)
	}
	botDir := filepath.Join(stateDir, name)
	b.app = clientcore.New(clientcore.Options{
		Audio:                b.audio,
		OnVoiceLate:          b.late.add,
		OnVoicePlayoutTiming: observeTiming,
		IdentityPath:         filepath.Join(botDir, "client.seed"),
		PinsPath:             filepath.Join(botDir, "voice-pins.json"),
	})
	b.app.SetRNNoiseEnabled(false)
	b.app.SetVADEnabled(false)
	_ = b.app.SetMuted(true)
	// Avoid counting local notification sounds in the PCM received by a bot.
	_ = b.app.SetSoundVolume(0)
	return b
}

func prepareBots(ctx context.Context, bots []bot, channel domain.ChannelID) (domain.ChannelID, error) {
	for _, b := range bots {
		for {
			active, connected, capture := b.app.AudioConnectionState()
			if connected && capture {
				break
			}
			if !active {
				return 0, fmt.Errorf("%s stopped before joining: %s", b.name, b.app.LastError())
			}
			if err := wait(ctx, 50*time.Millisecond); err != nil {
				return 0, fmt.Errorf("wait for %s: %w", b.name, err)
			}
		}
		current := b.app.Snapshot().ChannelID
		if channel == 0 {
			channel = current
		}
		if channel == 0 {
			return 0, fmt.Errorf("%s has no default voice channel", b.name)
		}
		if current != channel {
			if err := b.app.JoinChannel(ctx, channel); err != nil {
				return 0, fmt.Errorf("%s: %w", b.name, err)
			}
		}
		if err := b.app.SetMuted(b.role != "speaker"); err != nil {
			return 0, fmt.Errorf("%s: %w", b.name, err)
		}
	}
	for _, b := range bots {
		_, connected, capture := b.app.AudioConnectionState()
		if !connected || !capture || b.app.Snapshot().ChannelID != channel {
			return 0, fmt.Errorf("%s is no longer ready in channel %d", b.name, channel)
		}
	}
	return channel, nil
}

func wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func closeBots(bots []bot) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var group sync.WaitGroup
	errs := make([]error, len(bots))
	for i, b := range bots {
		group.Go(func() {
			if err := b.app.Close(ctx); err != nil {
				errs[i] = fmt.Errorf("close %s: %w", b.name, err)
			}
		})
	}
	group.Wait()
	return errors.Join(errs...)
}
