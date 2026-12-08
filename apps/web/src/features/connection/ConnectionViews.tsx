import { useEffect, useRef, useState } from "react";
import { stats as fetchStats } from "../../api/http";
import type { ClientEvent, ConnectionStats, Status } from "../../api/types";
import { Icon } from "../../components/Icon";
import { useLocale } from "../../i18n/Locale";

// Desktop connection views (apps/desktop/frontend/src/features/connection) over the gateway.

export function EventPanel({ events, active }: { events: ClientEvent[]; active: boolean }) {
  const { m, htmlLang } = useLocale();
  const listRef = useRef<HTMLDivElement>(null);
  const stickToBottom = useRef(true);
  useEffect(() => {
    if (active && stickToBottom.current && listRef.current) listRef.current.scrollTop = listRef.current.scrollHeight;
  }, [events, active]);
  return <section className="panel event-panel" aria-label={m.channels.eventLog}>
    <div className="event-list" ref={listRef} onScroll={(event) => {
      const element = event.currentTarget;
      stickToBottom.current = element.scrollHeight - element.scrollTop - element.clientHeight < 12;
    }}>{events.length === 0 ? <div className="empty-event">{m.channels.eventsEmpty}</div> :
      events.map((item) => <div className={`event-row kind-${item.kind}`} key={item.sequence}>
        <time>{new Date(item.time).toLocaleTimeString(htmlLang, { hour: "2-digit", minute: "2-digit", second: "2-digit" })}</time>
        <span className="event-marker" /><span>{item.message}</span>
      </div>)}</div>
  </section>;
}

// The status line of the user footer; a click opens the link statistics.
export function ConnectionStatsPopup({ sessionId, status }: { sessionId: string; status: Status }) {
  const { m, w } = useLocale();
  const [open, setOpen] = useState(false);
  const [stats, setStats] = useState<ConnectionStats | null>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const popupRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (status === "disconnected") setOpen(false);
    setStats(null);
  }, [sessionId, status]);

  useEffect(() => {
    if (!open) return;
    let active = true;
    let busy = false;
    const request = async () => {
      if (busy) return;
      busy = true;
      try {
        const next = await fetchStats(AbortSignal.timeout(3000));
        if (active) setStats(next.sessionId === sessionId && next.status === "connected" ? next : null);
      } catch {
        if (active) setStats(null);
      } finally { busy = false; }
    };
    void request();
    const timer = window.setInterval(() => void request(), 1000);
    return () => { active = false; window.clearInterval(timer); };
  }, [open, sessionId]);

  useEffect(() => {
    if (!open) return;
    const outside = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!buttonRef.current?.contains(target) && !popupRef.current?.contains(target)) setOpen(false);
    };
    const escape = (event: KeyboardEvent) => { if (event.key === "Escape") { setOpen(false); buttonRef.current?.focus(); } };
    document.addEventListener("pointerdown", outside);
    document.addEventListener("keydown", escape);
    return () => { document.removeEventListener("pointerdown", outside); document.removeEventListener("keydown", escape); };
  }, [open]);

  const statusLabel = m.connection.status[status] ?? status;
  const connected = status === "connected";
  const ping = stats?.pingAvailable ? m.connection.pingValue(stats.pingMs.toFixed(0), stats.pingVariationAvailable ? stats.pingVariationMs.toFixed(1) : "") : "—";
  const frames = (value?: { actual: number }) => connected && value && value.actual >= 1 && value.actual <= 3 ? `${value.actual}` : "—";
  return <div className="connection-stats-anchor">
    <button ref={buttonRef} type="button" className={`status-pill ${status}`} aria-label={m.connection.statsButton(statusLabel)}
      aria-expanded={open} aria-controls="connection-stats-popup" onClick={() => setOpen((value) => !value)}>
      <span className="status-dot" /><span className="status-label">{statusLabel}</span>
    </button>
    {open && <div ref={popupRef} id="connection-stats-popup" className="connection-stats-popup" role="region" aria-label={m.connection.statsRegion}>
      <h2>{m.connection.statsTitle}</h2>
      <div className="connection-stat-row"><span>{m.connection.ping}</span><strong>{ping}</strong></div>
      <div className="connection-stat-row"><span title={m.connection.lossWindow}>{m.connection.lossCompact}</span><strong>
        <span title={m.connection.lossIn}>↓ {connected && stats?.incomingKnown ? `${stats.incomingLoss.toFixed(1)}%` : "—"}</span>
        {" / "}<span title={m.connection.lossOut}>↑ {connected && stats?.outgoingKnown ? `${stats.outgoingLoss.toFixed(1)}%` : "—"}</span>
      </strong></div>
      <div className="connection-stat-row"><span title={m.connection.protectionTitle}>{m.connection.protection}</span>
        <strong>↓ {frames(stats?.voice?.incoming)} / ↑ {frames(stats?.voice?.outgoing)}</strong></div>
      <details className="connection-voice-details"><summary title={m.connection.lossWindow}>{m.connection.details}</summary>
        <div className="connection-stat-row"><span title={m.connection.recoveredTitle}>{m.connection.recovered}</span><strong>↓ {stats?.incomingKnown ? stats.voice.incoming.restored : "—"} / ↑ {stats?.outgoingKnown ? stats.voice.outgoing.restored : "—"}</strong></div>
        <div className="connection-stat-row"><span title={m.connection.plcTitle}>{m.connection.plc}</span><strong>{stats?.incomingKnown ? stats.voice.incoming.plc : "—"}</strong></div>
        <div className="connection-stat-row"><span>{m.connection.late}</span><strong>↓ {stats?.incomingKnown ? stats.voice.incoming.late : "—"} / ↑ {stats?.outgoingKnown ? stats.voice.outgoing.late : "—"}</strong></div>
        <div className="connection-stat-row"><span title={m.connection.burstsTitle}>{m.connection.bursts}</span><strong>{stats?.incomingKnown ? `${stats.lossBurstsSingle} / ${stats.lossBurstsDouble} / ${stats.lossBurstsLong}` : "—"}</strong></div>
      </details>
      <p className="device-hint">{w.settings.statsNote}</p>
    </div>}
  </div>;
}

export function ConnectionProgress({ status, error, events, onCancel }: { status: string; error: string; events: ClientEvent[]; onCancel: () => void }) {
  const { m } = useLocale();
  const [startedAt] = useState(Date.now);
  const [elapsed, setElapsed] = useState(0);
  const connected = status === "connected";
  const reconnecting = status === "reconnecting";
  useEffect(() => {
    const timer = window.setInterval(() => setElapsed(Math.floor((Date.now() - startedAt) / 1000)), 1000);
    return () => window.clearInterval(timer);
  }, [startedAt]);
  return <section className="connection-progress-wrap" aria-label={m.connection.statsRegion}>
    <div className="connection-progress">
      <div role="status" className="connection-progress-heading">
        <h1><span className={connected ? "connection-progress-dot connected" : "connection-progress-dot"} aria-hidden="true" />
          {connected ? m.channels.waitingChannel : reconnecting ? m.connection.connectionLost : m.connection.awaitingServer}</h1>
        <p>{connected ? m.connection.selectChannelHint : reconnecting ? m.connection.connectionLostHint : m.connection.waitingServerHint}</p>
      </div>
      {!connected && <span className="connection-progress-elapsed">{m.connection.elapsed} {Math.floor(elapsed / 60)}:{String(elapsed % 60).padStart(2, "0")}</span>}
      <div className="connection-progress-actions"><button type="button" className="connection-cancel" onClick={onCancel}>
        <Icon name="disconnect" />{connected ? m.connection.disconnect : m.connection.cancelConnection}</button></div>
      {error && <div className="form-error" role="alert">{error}</div>}
    </div>
    <div className="connection-progress-log"><h2>{m.channels.eventLog}</h2><EventPanel events={events} active /></div>
  </section>;
}
