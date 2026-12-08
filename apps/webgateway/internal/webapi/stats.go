package webapi

import (
	"net/http"

	"uniclog.io/sonoryx/internal/clientcore"
)

// statsView mirrors the desktop ConnectionStatsDTO fields the status popup
// reads. It covers the gateway's Sonoryx UDP leg, not the browser's WebRTC leg.
type statsView struct {
	SessionID              string         `json:"sessionId"`
	Status                 string         `json:"status"`
	PingMS                 float64        `json:"pingMs"`
	PingVariationMS        float64        `json:"pingVariationMs"`
	PingAvailable          bool           `json:"pingAvailable"`
	PingVariationAvailable bool           `json:"pingVariationAvailable"`
	IncomingLoss           float64        `json:"incomingLoss"`
	IncomingKnown          bool           `json:"incomingKnown"`
	OutgoingLoss           float64        `json:"outgoingLoss"`
	OutgoingKnown          bool           `json:"outgoingKnown"`
	LossBurstsSingle       int            `json:"lossBurstsSingle"`
	LossBurstsDouble       int            `json:"lossBurstsDouble"`
	LossBurstsLong         int            `json:"lossBurstsLong"`
	Voice                  voiceStatsView `json:"voice"`
}

type voiceStatsView struct {
	Incoming voiceDirectionView `json:"incoming"`
	Outgoing voiceDirectionView `json:"outgoing"`
}

type voiceDirectionView struct {
	Known    bool   `json:"known"`
	Desired  byte   `json:"desired"`
	Allowed  byte   `json:"allowed"`
	Actual   byte   `json:"actual"`
	Reason   byte   `json:"reason"`
	Limited  bool   `json:"limited"`
	Restored uint64 `json:"restored"`
	Late     uint64 `json:"late"`
	PLC      uint64 `json:"plc"`
}

func (h *handler) stats(w http.ResponseWriter, r *http.Request) {
	s := h.require(w, r)
	if s == nil {
		return
	}
	stats := s.Core.ConnectionStats()
	status := "disconnected"
	switch stats.Status {
	case clientcore.ConnectionConnected:
		status = "connected"
	case clientcore.ConnectionConnecting:
		status = "connecting"
	case clientcore.ConnectionReconnecting:
		status = "reconnecting"
	}
	voice := stats.Voice
	jsonReply(w, http.StatusOK, statsView{
		SessionID: decimal(stats.SessionID), Status: status,
		PingMS: stats.PingMS, PingVariationMS: stats.PingVariationMS, PingAvailable: stats.PingAvailable, PingVariationAvailable: stats.PingVariationAvailable,
		IncomingLoss: stats.IncomingLoss, IncomingKnown: stats.IncomingKnown, OutgoingLoss: stats.OutgoingLoss, OutgoingKnown: stats.OutgoingKnown,
		LossBurstsSingle: stats.LossBurstsSingle, LossBurstsDouble: stats.LossBurstsDouble, LossBurstsLong: stats.LossBurstsLong,
		Voice: voiceStatsView{
			Incoming: voiceDirectionView{Known: voice.RemoteKnown, Desired: voice.Remote.DesiredFrames, Allowed: voice.Remote.AllowedFrames, Actual: voice.RemoteActual,
				Reason: voice.Remote.Reason, Limited: voice.RemoteLimited, Restored: voice.Incoming.Restored, Late: voice.Incoming.Late, PLC: voice.Incoming.PLC},
			// Loss concealment runs only on received audio, so the outgoing direction has no PLC count (as on desktop).
			Outgoing: voiceDirectionView{Known: status == "connected", Desired: voice.Local.DesiredFrames, Allowed: voice.Local.AllowedFrames, Actual: voice.Actual,
				Reason: voice.Local.Reason, Limited: voice.Limited, Restored: voice.Outgoing.Restored, Late: voice.Outgoing.Late},
		},
	})
}

// previewSounds plays the selected sound pack into this session's audio.
func (h *handler) previewSounds(w http.ResponseWriter, r *http.Request) {
	if !h.origin(w, r) {
		return
	}
	s := h.require(w, r)
	if s == nil {
		return
	}
	if err := s.PreviewSounds(); err != nil {
		audioUpdateError(w, err, "Не удалось воспроизвести звуки")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// messageCue plays the incoming message cue; the page reports new messages
// as the desktop chat store does.
func (h *handler) messageCue(w http.ResponseWriter, r *http.Request) {
	if !h.origin(w, r) {
		return
	}
	s := h.require(w, r)
	if s == nil {
		return
	}
	s.MessageReceived()
	w.WriteHeader(http.StatusNoContent)
}
