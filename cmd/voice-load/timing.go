package main

import (
	"strconv"
	"sync/atomic"
	"time"

	"uniclog.io/sonoryx/internal/clientcore"
)

const (
	maxTimingRecords    = 8192
	maxAllTimingRecords = 32768
)

var timingHeader = []string{
	"time_utc", "elapsed_ms", "listener", "sender_session_id", "sender",
	"scheduled_utc", "selected_utc", "frame_deadline_utc", "next_frame_arrival_utc",
	"timer_late_ms", "select_to_tick_ms", "frame_overdue_ms",
	"next_sequence", "queued_frames", "dropped_frames", "released_frame", "dropped_trace_records_total",
}

type timingReport struct {
	*csvReport
	records chan timingRecord
	dropped atomic.Uint64
}

type timingRecord struct {
	listener string
	event    clientcore.VoicePlayoutTiming
}

func (r *timingReport) observer(listener string) func(clientcore.VoicePlayoutTiming) {
	return func(event clientcore.VoicePlayoutTiming) {
		select {
		case r.records <- timingRecord{listener: listener, event: event}:
		default:
			r.dropped.Add(1)
		}
	}
}

func (r *timingReport) sample(start time.Time, senderNames map[uint64]string) error {
	for range len(r.records) {
		record := <-r.records
		event := record.event
		if event.TickAt.Before(start) {
			continue
		}
		arrival := ""
		if !event.NextFrameArrival.IsZero() {
			arrival = event.NextFrameArrival.UTC().Format(time.RFC3339Nano)
		}
		row := []string{
			event.TickAt.UTC().Format(time.RFC3339Nano), strconv.FormatInt(event.TickAt.Sub(start).Milliseconds(), 10),
			record.listener, strconv.FormatUint(event.SenderSessionID, 10), csvParticipantName(senderNames[event.SenderSessionID]),
			event.ScheduledAt.UTC().Format(time.RFC3339Nano), event.SelectedAt.UTC().Format(time.RFC3339Nano),
			event.FrameDeadline.UTC().Format(time.RFC3339Nano), arrival,
			milliseconds(event.SelectedAt.Sub(event.ScheduledAt)), milliseconds(event.TickAt.Sub(event.SelectedAt)),
			milliseconds(event.TickAt.Sub(event.FrameDeadline)), strconv.FormatUint(uint64(event.NextSequence), 10),
			strconv.Itoa(event.QueuedFrames), strconv.Itoa(event.DroppedFrames), strconv.FormatBool(event.ReleasedFrame),
			strconv.FormatUint(r.dropped.Load(), 10),
		}
		if err := r.writer.Write(row); err != nil {
			return err
		}
	}
	return r.flush()
}

func milliseconds(duration time.Duration) string {
	return strconv.FormatFloat(float64(duration)/float64(time.Millisecond), 'f', 3, 64)
}
