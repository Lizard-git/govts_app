package client

import "time"

type VoiceLateReason string

const (
	VoiceLateHistoryWindow   VoiceLateReason = "history_window"
	VoiceLateSequenceBehind  VoiceLateReason = "sequence_behind"
	VoiceLateArrivalDeadline VoiceLateReason = "arrival_after_deadline"
	VoiceLateJitterInput     VoiceLateReason = "jitter_input_delay"
	VoiceLateQueueTrim       VoiceLateReason = "queue_trim"
	VoiceLatePlayoutBehind   VoiceLateReason = "playout_behind"
)

// VoiceLateEvent reports the discard point, not the underlying cause of a delay.
type VoiceLateEvent struct {
	SenderSessionID uint64
	Reason          VoiceLateReason
	Frames          uint32
}

// VoicePlayoutTiming describes one software tick for one initialized source.
// FrameDeadline and NextSequence refer to the buffer before processing the tick.
type VoicePlayoutTiming struct {
	SenderSessionID  uint64
	ScheduledAt      time.Time
	SelectedAt       time.Time
	TickAt           time.Time
	FrameDeadline    time.Time
	NextFrameArrival time.Time
	NextSequence     uint32
	QueuedFrames     int
	DroppedFrames    int
	ReleasedFrame    bool
}
