package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"uniclog.io/sonoryx/internal/domain"
)

type csvReport struct {
	file   *os.File
	writer *csv.Writer
}

var statsHeader = []string{
	"time_utc", "elapsed_ms", "client", "role", "connected", "session_id", "channel_id", "in_target_channel",
	"rtt_ms", "incoming_loss_pct", "outgoing_loss_pct", "restored_frames_window", "late_frames_window", "plc_frames_window",
	"capture_frames_total", "missed_capture_frames_total", "playback_samples_total",
}

func openCSV(path string, header []string) (*csvReport, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, fmt.Errorf("create CSV: %w", err)
	}
	r := &csvReport{file: file, writer: csv.NewWriter(file)}
	err = r.writer.Write(header)
	if err == nil {
		err = r.flush()
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return r, nil
}

func (r *csvReport) flush() error {
	r.writer.Flush()
	return r.writer.Error()
}

func (r *csvReport) close() error { return errors.Join(r.flush(), r.file.Close()) }

func (r *csvReport) measure(ctx context.Context, bots []bot, duration time.Duration, channel domain.ChannelID, late *csvReport, timing *timingReport) error {
	start := time.Now()
	senderNames := make(map[uint64]string)
	sample := func(now time.Time) error {
		if err := r.sample(bots, start, now, channel, late, senderNames); err != nil {
			return err
		}
		if timing != nil {
			return timing.sample(start, senderNames)
		}
		return nil
	}
	if err := sample(start); err != nil {
		return err
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	end := time.NewTimer(time.Until(start.Add(duration)))
	defer end.Stop()
	for {
		select {
		case <-ctx.Done():
			return sample(time.Now())
		case <-end.C:
			return sample(time.Now())
		case <-ticker.C:
			if err := sample(time.Now()); err != nil {
				return err
			}
		}
	}
}

func (r *csvReport) sample(bots []bot, start, now time.Time, channel domain.ChannelID, late *csvReport, senderNames map[uint64]string) error {
	stamp := now.UTC().Format(time.RFC3339Nano)
	elapsed := strconv.FormatInt(now.Sub(start).Milliseconds(), 10)
	for _, b := range bots {
		_, connected, _ := b.app.AudioConnectionState()
		stats := b.app.ConnectionStats()
		incoming := stats.Voice.Incoming
		view := b.app.Snapshot()
		for _, participant := range view.Participants {
			senderNames[participant.SessionID] = participant.DisplayName
		}
		if stats.SessionID != 0 {
			senderNames[stats.SessionID] = b.name
		}
		current := view.ChannelID
		row := []string{
			stamp, elapsed, b.name, b.role, strconv.FormatBool(connected), strconv.FormatUint(stats.SessionID, 10),
			strconv.FormatUint(uint64(current), 10), strconv.FormatBool(connected && current == channel),
			formatMetric(stats.PingMS, stats.PingAvailable), formatMetric(stats.IncomingLoss, stats.IncomingKnown),
			formatMetric(stats.OutgoingLoss, stats.OutgoingKnown), formatCount(incoming.Restored, stats.IncomingKnown),
			formatCount(incoming.Late, stats.IncomingKnown), formatCount(incoming.PLC, stats.IncomingKnown),
			strconv.FormatUint(b.audio.captureFrames.Load(), 10),
			strconv.FormatUint(b.audio.missedFrames.Load(), 10), strconv.FormatUint(b.audio.playedSamples.Load(), 10),
		}
		if err := r.writer.Write(row); err != nil {
			return err
		}
	}
	for _, b := range bots {
		if err := late.sampleLate(stamp, elapsed, b, senderNames); err != nil {
			return err
		}
	}
	return errors.Join(r.flush(), late.flush())
}

func formatMetric(value float64, available bool) string {
	if !available {
		return ""
	}
	return strconv.FormatFloat(value, 'f', 3, 64)
}

func formatCount(value uint64, available bool) string {
	if !available {
		return ""
	}
	return strconv.FormatUint(value, 10)
}
