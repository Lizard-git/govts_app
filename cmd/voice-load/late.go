package main

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"uniclog.io/sonoryx/internal/clientcore"
)

var lateHeader = []string{
	"time_utc", "elapsed_ms", "listener", "sender_session_id", "sender", "reason", "frames",
}

type lateKey struct {
	sender uint64
	reason string
}

type lateCounter struct {
	mu     sync.Mutex
	counts map[lateKey]uint64
}

func (c *lateCounter) add(event clientcore.VoiceLateEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts == nil {
		c.counts = make(map[lateKey]uint64)
	}
	c.counts[lateKey{sender: event.SenderSessionID, reason: string(event.Reason)}] += uint64(event.Frames)
}

func (c *lateCounter) take() map[lateKey]uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	counts := c.counts
	c.counts = nil
	return counts
}

func (r *csvReport) sampleLate(stamp, elapsed string, b bot, senderNames map[uint64]string) error {
	counts := b.late.take()
	keys := slices.SortedFunc(maps.Keys(counts), func(a, b lateKey) int {
		if bySender := cmp.Compare(a.sender, b.sender); bySender != 0 {
			return bySender
		}
		return cmp.Compare(a.reason, b.reason)
	})
	for _, key := range keys {
		row := []string{
			stamp, elapsed, b.name, strconv.FormatUint(key.sender, 10), csvParticipantName(senderNames[key.sender]),
			key.reason, strconv.FormatUint(counts[key], 10),
		}
		if err := r.writer.Write(row); err != nil {
			return err
		}
	}
	return nil
}

func csvParticipantName(name string) string {
	if trimmed := strings.TrimSpace(name); trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		// Participant names from other users must stay text in spreadsheets.
		return "'" + name
	}
	return name
}
