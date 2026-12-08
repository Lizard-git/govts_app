import { useEffect, useRef, useState, type CSSProperties, type DragEvent } from "react";
import { createPortal } from "react-dom";
import { messageFor, post, request } from "../../api/http";
import type { Participant } from "../../api/types";
import { Icon } from "../../components/Icon";
import { avatarStyle } from "../../components/avatar";
import { useLocale } from "../../i18n/Locale";

// The desktop participant row and stage card
// (apps/desktop/frontend/src/features/participants/ParticipantRow.tsx) over the gateway API.

type MenuState = { x: number; y: number; volume: number } | null;

function MicOffIcon() {
  return <svg viewBox="0 0 24 24" focusable="false" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M12 3a3 3 0 0 0-3 3v6a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3Z" /><path d="M19 11a7 7 0 0 1-7 7 7 7 0 0 1-7-7" /><path d="M12 18v3" /><path d="m3 3 18 18" />
  </svg>;
}

function SoundOffIcon() {
  return <svg viewBox="0 0 24 24" focusable="false" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M4 13v-1a8 8 0 0 1 16 0v1" /><path d="M4 13a2 2 0 0 0 2 2h1v-5H6a2 2 0 0 0-2 2Z" /><path d="M20 13a2 2 0 0 1-2 2h-1v-5h1a2 2 0 0 1 2 2Z" /><path d="m3 3 18 18" />
  </svg>;
}

function AwayIcon() {
  return <svg viewBox="0 0 24 24" focusable="false" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M20.5 13.2A8.5 8.5 0 0 1 10.8 3.5a8.5 8.5 0 1 0 9.7 9.7Z" />
  </svg>;
}

function SpeakerIcon({ muted = false }: { muted?: boolean }) {
  return <svg viewBox="0 0 24 24" focusable="false" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M11 5 6 9H3v6h3l5 4V5Z" />
    {muted ? <><path d="m16 9 5 6" /><path d="m21 9-5 6" /></> : <><path d="M15.5 9.5a4 4 0 0 1 0 5" /><path d="M18.3 6.7a8 8 0 0 1 0 10.6" /></>}
  </svg>;
}

export function ParticipantRow({ participant, local, canKick, canBan, canDrag, canWake = false, depth, onError, onDragStart, onDragEnd, onMessage, onWake, variant = "tree", sharingScreen = false }: {
  participant: Participant;
  local: boolean;
  canKick: boolean;
  canBan: boolean;
  canDrag: boolean;
  canWake?: boolean;
  depth: number;
  onError: (message: string) => void;
  onDragStart?: (event: DragEvent<HTMLDivElement>, participant: Participant) => void;
  onDragEnd?: () => void;
  onMessage: (participant: Participant) => void;
  onWake?: (participant: Participant) => void;
  variant?: "tree" | "stage";
  sharingScreen?: boolean;
}) {
  const { m } = useLocale();
  const [menu, setMenu] = useState<MenuState>(null);
  const rowRef = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const timerRef = useRef<number | undefined>(undefined);
  const path = "/api/audio/participants/" + participant.id;
  const name = participant.name;
  const canMessage = participant.userId !== "0";

  const open = async (x: number, y: number) => {
    if (local) return;
    setMenu({ x, y, volume: 1 });
    try {
      const { volume } = await request<{ volume: number }>(path);
      setMenu((current) => current && current.x === x && current.y === y ? { ...current, volume } : current);
    } catch (error) {
      onError(messageFor(error));
    }
  };
  const close = () => {
    setMenu(null);
    rowRef.current?.focus();
  };
  const setVolume = (volume: number, immediate = false) => {
    setMenu((current) => current ? { ...current, volume } : current);
    window.clearTimeout(timerRef.current);
    const commit = () => void post<{ volume: number }>(path, { volume }).catch((error) => onError(messageFor(error)));
    if (immediate) commit();
    else timerRef.current = window.setTimeout(commit, 40);
  };
  const setVolumeLevel = (level: number, immediate = false) => setVolume((level / 100) ** 2, immediate);
  const moderate = async (action: "kick" | "ban") => {
    if (action === "ban" && !window.confirm(m.people.banConfirm(name))) return;
    try {
      await post<void>("/api/moderation", { action, participantId: participant.id });
      close();
    } catch (error) {
      onError(messageFor(error));
    }
  };

  useEffect(() => () => window.clearTimeout(timerRef.current), []);
  useEffect(() => {
    if (!menu) return;
    const dismiss = (event: PointerEvent) => { if (!menuRef.current?.contains(event.target as Node)) close(); };
    const keydown = (event: KeyboardEvent) => { if (event.key === "Escape") close(); };
    window.addEventListener("pointerdown", dismiss);
    window.addEventListener("keydown", keydown);
    requestAnimationFrame(() => (menuRef.current?.querySelector<HTMLInputElement>("input") ?? menuRef.current?.querySelector<HTMLButtonElement>("button"))?.focus());
    return () => {
      window.removeEventListener("pointerdown", dismiss);
      window.removeEventListener("keydown", keydown);
    };
  }, [menu?.x, menu?.y]);

  const position = menu ? {
    left: Math.max(8, Math.min(menu.x, window.innerWidth - 284)),
    top: Math.max(8, Math.min(menu.y, window.innerHeight - 320)),
  } : undefined;
  const volumeLevel = menu ? Math.round(Math.sqrt(menu.volume) * 100) : 100;
  const speaking = participant.speaking && !participant.muted && !participant.deafened && !participant.away;
  const state = participant.away ? "away" : participant.muted ? "muted" : participant.deafened ? "deafened" : speaking ? "speaking" : "silent";
  const initial = name.slice(0, 1).toUpperCase();
  const you = local ? m.people.you : "";
  return <>
    <div ref={rowRef} className={`${variant === "stage" ? "stage-participant" : "participant-row"} participant-${variant} ${speaking ? "speaking" : ""} ${participant.muted ? "muted" : ""} ${canDrag ? "draggable" : ""} ${local ? "local" : ""}`}
      style={{ ...avatarStyle(name), ...(variant === "stage" ? {} : { paddingLeft: 30 + depth * 18 }) }}
      data-voice-state={state}
      tabIndex={local ? -1 : 0}
      draggable={canDrag}
      title={local ? undefined : name}
      onDragStart={(event) => onDragStart?.(event, participant)} onDragEnd={onDragEnd}
      onDoubleClick={(event) => {
        event.stopPropagation();
        if (local || !canMessage) return;
        setMenu(null);
        onMessage(participant);
      }}
      onClick={(event) => {
        // Touch screens have no right button: a tap opens the menu.
        if (local || (event.nativeEvent as PointerEvent).pointerType !== "touch") return;
        void open(event.clientX, event.clientY);
      }}
      onContextMenu={(event) => {
        event.preventDefault();
        if (local) return;
        void open(event.clientX, event.clientY);
      }}
      onKeyDown={(event) => {
        if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10") || event.key === "Enter") {
          event.preventDefault();
          if (local) return;
          const bounds = event.currentTarget.getBoundingClientRect();
          void open(bounds.left + 40, bounds.bottom);
        }
      }}>{variant === "stage" ? <>
        <span className="stage-avatar-wrap"><span className="stage-avatar">{initial}</span>
          {(participant.away || participant.muted || participant.deafened) && <span className="stage-state-badge" aria-hidden="true">{participant.away ? <AwayIcon /> : participant.muted ? <MicOffIcon /> : <SoundOffIcon />}</span>}
        </span>
        <span className="stage-label"><span className="stage-name" title={`${name}${you}`}>{name}{you}</span></span>
        <span className="stage-voice" aria-label={participant.muted ? m.people.micOff : participant.deafened ? m.people.soundOff : speaking ? m.people.speaking : m.people.silent}>
          {sharingScreen && <span className="participant-screen" title={m.people.sharing} aria-label={m.people.sharing}><Icon name="screen" /></span>}
          {participant.away && <span className="participant-flag away" title={m.people.away} aria-label={m.people.away}><AwayIcon /></span>}
          {participant.muted ? <span title={m.people.micOff}><MicOffIcon /></span> : participant.deafened ? <span title={m.people.soundOff}><SoundOffIcon /></span> : speaking ? <span className="voice-bars"><i /><i /><i /><i /><i /></span> : null}
        </span>
        <span className="stage-state-label">{participant.away ? m.people.awayShort : participant.muted ? m.people.micOffShort : participant.deafened ? m.people.soundOffShort : speaking ? <><Icon name="voice" />{m.people.speaking}</> : m.people.inVoice}</span>
      </> : <><span className="avatar">{initial}</span>
        <span className="participant-label"><span className="participant-name" title={name}>{name}{you}</span></span>
        <span className="participant-status">
          {sharingScreen && <span className="participant-screen" title={m.people.sharing} aria-label={m.people.sharing}><Icon name="screen" /></span>}
          {participant.away && <span className="participant-flag away" title={m.people.away} aria-label={m.people.away}><AwayIcon /></span>}
          {participant.muted && <span className="participant-flag" title={m.people.micOff} aria-label={m.people.micOff}><MicOffIcon /></span>}
          {participant.deafened && <span className="participant-flag" title={m.people.soundOff} aria-label={m.people.soundOff}><SoundOffIcon /></span>}
          <span className="speaking-ring" aria-label={speaking ? m.people.speaking : m.people.silent}>{speaking && <Icon name="voice" />}</span>
        </span></>}
    </div>
    {!local && menu && createPortal(<div ref={menuRef} className="participant-menu" role="menu" style={position} aria-label={m.people.manage(name)}>
      <div className="participant-menu-user">
        <span className="participant-menu-avatar" style={avatarStyle(name)} aria-hidden="true">{initial}</span>
        <strong>{name}</strong>
      </div>
      <div className="participant-menu-separator" />
      <div className="participant-volume-heading">
        <label htmlFor={`participant-volume-${participant.id}`}>{m.people.volume}</label>
        <output>{volumeLevel}pt.</output>
      </div>
      <div className="participant-volume-control">
        <span className="participant-volume-icon" aria-hidden="true"><SpeakerIcon muted={menu.volume === 0} /></span>
        <input id={`participant-volume-${participant.id}`} type="range" min="0" max="300" step="1"
          style={{ "--participant-volume": `${volumeLevel / 300 * 100}%` } as CSSProperties}
          value={volumeLevel} onChange={(event) => setVolumeLevel(Number(event.target.value))}
          onPointerUp={(event) => setVolumeLevel(Number(event.currentTarget.value), true)}
          onKeyUp={(event) => setVolumeLevel(Number(event.currentTarget.value), true)} />
      </div>
      <div className="participant-menu-actions">
        {canMessage && <button type="button" role="menuitem" onClick={() => { onMessage(participant); close(); }}><span><Icon name="chat" /></span>{m.people.message}</button>}
        {canWake && onWake && <button type="button" role="menuitem" onClick={() => { onWake(participant); close(); }}><span aria-hidden="true"><Icon name="voice" /></span>{m.people.wake}</button>}
        <button type="button" role="menuitem" className={menu.volume === 0 ? "active" : ""} onClick={() => setVolume(menu.volume === 0 ? 1 : 0, true)}>
          <span aria-hidden="true"><SpeakerIcon muted={menu.volume !== 0} /></span>{menu.volume === 0 ? m.people.unmute : m.people.mute}
        </button>
        {canKick && <button type="button" role="menuitem" className="is-danger" onClick={() => void moderate("kick")}><span aria-hidden="true"><Icon name="disconnect" /></span>{m.people.kick}</button>}
        {canBan && <button type="button" role="menuitem" className="is-danger" onClick={() => void moderate("ban")}><span aria-hidden="true"><Icon name="shield" /></span>{m.people.ban}</button>}
      </div>
    </div>, document.body)}
  </>;
}
