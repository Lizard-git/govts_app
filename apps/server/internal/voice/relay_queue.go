package voice

import (
	"context"
	"log"
	"sync"
	"time"

	"uniclog.io/sonoryx/internal/logging"
	"uniclog.io/sonoryx/internal/transport/udp"
)

const (
	voiceRelayQueueSize   = 8
	voiceRelayBatchSize   = 4
	voiceRelayBatchDelay  = 4 * time.Millisecond
	voiceRelaySendReserve = 12 * time.Millisecond
	voiceRelayWaitLimit   = int(voiceRelayMaxAge / time.Millisecond)
)

type voiceRelayWait struct {
	buckets [voiceRelayWaitLimit + 1]uint64
	count   uint64
}

func (w *voiceRelayWait) add(wait time.Duration) {
	bucket := min(voiceRelayWaitLimit, int(max(0, wait-1)/time.Millisecond))
	w.buckets[bucket]++
	w.count++
}

// percentile returns an upper bound in milliseconds. One past the limit
// denotes the overflow bucket, and zero means no observations.
func (w *voiceRelayWait) percentile(percent uint64) int {
	if w.count == 0 {
		return 0
	}
	rank := w.count - w.count*(100-percent)/100
	var cumulative uint64
	for bucket, count := range w.buckets {
		cumulative += count
		if cumulative >= rank {
			return bucket + 1
		}
	}
	return voiceRelayWaitLimit + 1
}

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
	enqueued, evicted, expired  voiceRelayVolume
	fanout                      voiceRelayWriteExpiries
	mixedDatagrams, mixedGroups uint64
	dequeuedWait, evictedWait   voiceRelayWait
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
	job.queuedAt = time.Now()
	q.stats.enqueued.add(job)
	var evicted voiceRelayJob
	if q.count == len(q.jobs) {
		evicted = q.jobs[0]
		q.stats.evicted.add(evicted)
		q.stats.evictedWait.add(job.queuedAt.Sub(evicted.queuedAt))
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
	q.stats.dequeuedWait.add(time.Since(job.queuedAt))
	copy(q.jobs[:], q.jobs[1:q.count])
	q.count--
	q.jobs[q.count] = voiceRelayJob{}
	return job, true
}

func (q *voiceRelayQueue) collect(ctx context.Context, first voiceRelayJob) []voiceRelayJob {
	jobs := []voiceRelayJob{first}
	capable := false
	for _, recipient := range first.recipients {
		if recipient.relay {
			capable = true
			break
		}
	}
	if !capable {
		return jobs
	}
	now := time.Now()
	if !now.Before(first.deadline) {
		return jobs
	}
	batchUntil := now.Add(voiceRelayBatchDelay)
	waitUntil := batchUntil
	if limit := first.deadline.Add(-voiceRelaySendReserve); limit.Before(waitUntil) {
		waitUntil = limit
	}
	var timer *time.Timer
	for len(jobs) < voiceRelayBatchSize && time.Now().Before(batchUntil) {
		if next, ok := q.pop(); ok {
			jobs = append(jobs, next)
			continue
		}
		wait := time.Until(waitUntil)
		if wait <= 0 {
			return jobs
		}
		if timer == nil {
			timer = time.NewTimer(wait)
			defer timer.Stop()
		}
		select {
		case <-ctx.Done():
			return jobs
		case <-timer.C:
			return jobs
		case <-q.ready:
		}
	}
	return jobs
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
		jobs := q.collect(ctx, job)
		if ctx.Err() != nil {
			for _, next := range jobs {
				timing.recordSample(next.timing)
			}
			return
		}
		var expiries voiceRelayWriteExpiries
		var mixed voiceRelayBatch
		var batch *voiceRelayBatch
		if len(jobs) > 1 {
			mixed.outputs = make(map[voiceRecipient][]voiceRelayDatagram, len(job.recipients))
			batch = &mixed
		}
		for _, next := range jobs {
			if time.Now().Before(next.deadline) {
				if err := next.send(conn, hub, &expiries, batch); err != nil {
					rejected.RecordKind("voice_packet", err, next.senderAddr)
				}
			} else {
				q.mu.Lock()
				q.stats.expired.add(next)
				q.mu.Unlock()
			}
		}
		if batch != nil {
			if err := batch.send(conn, hub, &expiries); err != nil {
				rejected.RecordKind("voice_packet", err, nil)
			}
		}
		if expiries != (voiceRelayWriteExpiries{}) || mixed.mixedDatagrams > 0 {
			q.mu.Lock()
			q.stats.fanout.primary += expiries.primary
			q.stats.fanout.repair += expiries.repair
			q.stats.mixedDatagrams += mixed.mixedDatagrams
			q.stats.mixedGroups += mixed.groups
			q.mu.Unlock()
		}
		for _, next := range jobs {
			timing.recordSample(next.timing)
		}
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
	log.Printf("voice relay queue: pending_jobs=%d enqueued_jobs=%d enqueued_frames=%d enqueued_frame_recipients=%d evicted_jobs=%d evicted_frames=%d evicted_frame_recipients=%d expired_jobs=%d expired_frames=%d expired_frame_recipients=%d fanout_expired_primary=%d fanout_expired_repair=%d mixed_datagrams=%d mixed_groups=%d dequeued_wait_samples=%d dequeued_wait_p95_ms=%d dequeued_wait_p99_ms=%d evicted_wait_samples=%d evicted_wait_p95_ms=%d evicted_wait_p99_ms=%d",
		stats.pending, stats.enqueued.jobs, stats.enqueued.frames, stats.enqueued.frameRecipients,
		stats.evicted.jobs, stats.evicted.frames, stats.evicted.frameRecipients,
		stats.expired.jobs, stats.expired.frames, stats.expired.frameRecipients,
		stats.fanout.primary, stats.fanout.repair, stats.mixedDatagrams, stats.mixedGroups,
		stats.dequeuedWait.count, stats.dequeuedWait.percentile(95), stats.dequeuedWait.percentile(99),
		stats.evictedWait.count, stats.evictedWait.percentile(95), stats.evictedWait.percentile(99))
}
