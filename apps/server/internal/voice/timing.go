package voice

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"uniclog.io/sonoryx/internal/transport/udp"
)

type voiceTimingSample struct {
	at                                                  time.Time
	handle, fanout, policyWait, hubWait, recipientWait  time.Duration
	udpGateWait, setDeadline, codecWait, encode, socket time.Duration
	maxSocket                                           time.Duration
	recipients, sendAttempts, socketWrites, sendErrors  int
	expiredBeforeWrite, expiredDuringWrite              int
}

func (s *voiceTimingSample) begin() time.Time {
	if s != nil {
		return time.Now()
	}
	return time.Time{}
}

func (s *voiceTimingSample) recordWrite(t udp.PacketWriteTiming, err error) {
	s.sendAttempts++
	s.udpGateWait += t.GateWait
	s.setDeadline += t.SetDeadline
	s.codecWait += t.CodecWait
	s.encode += t.Encode
	s.socket += t.SocketWrite
	s.maxSocket = max(s.maxSocket, t.SocketWrite)
	if t.SocketAttempted {
		s.socketWrites++
	}
	if err != nil {
		s.sendErrors++
		if errors.Is(err, udp.ErrSendExpired) {
			s.expiredDuringWrite++
		}
	}
}

// VoiceTiming writes one record per received voice datagram off the UDP loop.
// When the CSV writer falls behind, the reader drops diagnostic records only.
type VoiceTiming struct {
	rows    chan voiceTimingSample
	done    chan error
	dropped atomic.Uint64
}

func OpenVoiceTiming(path string) (*VoiceTiming, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open voice timing CSV: %w", err)
	}
	writer := csv.NewWriter(file)
	err = writer.Write([]string{
		"time_utc", "handle_ns", "fanout_ns", "policy_wait_ns", "hub_wait_ns", "recipient_wait_ns",
		"udp_gate_wait_ns", "set_write_deadline_ns", "codec_wait_ns", "encode_ns", "socket_write_ns", "max_socket_write_ns",
		"recipients", "send_attempts", "socket_writes", "send_errors", "expired_before_write", "expired_during_write", "trace_dropped_total",
	})
	if err == nil {
		writer.Flush()
		err = writer.Error()
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	t := &VoiceTiming{rows: make(chan voiceTimingSample, 2048), done: make(chan error, 1)}
	go t.write(file, writer)
	return t, nil
}

func (t *VoiceTiming) recordSample(sample *voiceTimingSample) {
	if t == nil || sample == nil {
		return
	}
	select {
	case t.rows <- *sample:
	default:
		t.dropped.Add(1)
	}
}

// Close flushes the CSV after ServeUDP has stopped.
func (t *VoiceTiming) Close() error {
	close(t.rows)
	return <-t.done
}

func (t *VoiceTiming) write(file *os.File, writer *csv.Writer) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case row, ok := <-t.rows:
			if !ok {
				writer.Flush()
				t.done <- errors.Join(writer.Error(), file.Close())
				return
			}
			_ = writer.Write([]string{
				row.at.UTC().Format(time.RFC3339Nano), ns(row.handle), ns(row.fanout), ns(row.policyWait), ns(row.hubWait), ns(row.recipientWait),
				ns(row.udpGateWait), ns(row.setDeadline), ns(row.codecWait), ns(row.encode), ns(row.socket), ns(row.maxSocket),
				strconv.Itoa(row.recipients), strconv.Itoa(row.sendAttempts), strconv.Itoa(row.socketWrites), strconv.Itoa(row.sendErrors),
				strconv.Itoa(row.expiredBeforeWrite), strconv.Itoa(row.expiredDuringWrite), strconv.FormatUint(t.dropped.Load(), 10),
			})
		case <-ticker.C:
			writer.Flush()
		}
	}
}

func ns(d time.Duration) string { return strconv.FormatInt(d.Nanoseconds(), 10) }
