package voice

import (
	"context"
	"log"
	"sync"
	"time"

	"uniclog.io/sonoryx/internal/logging"
	"uniclog.io/sonoryx/internal/transport/udp"
)

const voiceRelayQueueSize = 4

type voiceRelayVolume struct {
	jobs, frames, frameRecipients uint64
}

func (v *voiceRelayVolume) add(job voiceRelayJob) {
	// added contains new source frames, excluding routine redundant copies.
	frames := uint64(len(job.added))
	v.jobs++
	v.frames += frames
	v.frameRecipients += frames * uint64(len(job.recipients))
}

type voiceRelayWriteExpiries struct {
	primary, repair uint64
}

func (e *voiceRelayWriteExpiries) record(primary bool) {
	if e == nil {
		return
	}
	if primary {
		e.primary++
	} else {
		e.repair++
	}
}

type voiceRelayQueueStats struct {
	enqueued, evicted, expired voiceRelayVolume
	fanout                     voiceRelayWriteExpiries
}

type voiceRelayQueueSnapshot struct {
	voiceRelayQueueStats
	pending int
}

type voiceRelayQueue struct {
	mu    sync.Mutex
	jobs  [voiceRelayQueueSize]voiceRelayJob
	count int
	ready chan struct{}
	stats voiceRelayQueueStats
}

// push replaces the oldest waiting job when full. Socket writes run outside mu.
func (q *voiceRelayQueue) push(job voiceRelayJob) voiceRelayJob {
	q.mu.Lock()
	q.stats.enqueued.add(job)
	var evicted voiceRelayJob
	if q.count == len(q.jobs) {
		evicted = q.jobs[0]
		q.stats.evicted.add(evicted)
		copy(q.jobs[:], q.jobs[1:])
		q.count--
	}
	q.jobs[q.count] = job
	q.count++
	q.mu.Unlock()

	select {
	case q.ready <- struct{}{}:
	default:
	}
	return evicted
}

func (q *voiceRelayQueue) pop() (voiceRelayJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.count == 0 {
		return voiceRelayJob{}, false
	}
	job := q.jobs[0]
	copy(q.jobs[:], q.jobs[1:q.count])
	q.count--
	q.jobs[q.count] = voiceRelayJob{}
	return job, true
}

func (q *voiceRelayQueue) run(ctx context.Context, conn *udp.ServerPacketConn, hub *Hub, rejected *logging.Failures, timing *VoiceTiming) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var reported voiceRelayQueueSnapshot
	defer q.report(&reported)
	for ctx.Err() == nil {
		select {
		case <-ticker.C:
			q.report(&reported)
		default:
		}
		job, ok := q.pop()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				q.report(&reported)
			case <-q.ready:
			}
			continue
		}
		if time.Now().Before(job.deadline) {
			var expiries voiceRelayWriteExpiries
			if err := job.send(conn, hub, &expiries); err != nil {
				rejected.RecordKind("voice_packet", err, job.senderAddr)
			}
			if expiries != (voiceRelayWriteExpiries{}) {
				q.mu.Lock()
				q.stats.fanout.primary += expiries.primary
				q.stats.fanout.repair += expiries.repair
				q.mu.Unlock()
			}
		} else {
			q.mu.Lock()
			q.stats.expired.add(job)
			q.mu.Unlock()
		}
		timing.recordSample(job.timing)
	}
}

func (q *voiceRelayQueue) report(previous *voiceRelayQueueSnapshot) {
	q.mu.Lock()
	stats := voiceRelayQueueSnapshot{voiceRelayQueueStats: q.stats, pending: q.count}
	q.mu.Unlock()
	if stats == *previous {
		return
	}
	*previous = stats
	log.Printf("voice relay queue: pending_jobs=%d enqueued_jobs=%d enqueued_frames=%d enqueued_frame_recipients=%d evicted_jobs=%d evicted_frames=%d evicted_frame_recipients=%d expired_jobs=%d expired_frames=%d expired_frame_recipients=%d fanout_expired_primary=%d fanout_expired_repair=%d",
		stats.pending, stats.enqueued.jobs, stats.enqueued.frames, stats.enqueued.frameRecipients,
		stats.evicted.jobs, stats.evicted.frames, stats.evicted.frameRecipients,
		stats.expired.jobs, stats.expired.frames, stats.expired.frameRecipients,
		stats.fanout.primary, stats.fanout.repair)
}
