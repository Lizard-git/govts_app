import { useMemo, useState, type ReactNode } from "react";
import type { Channel, Participant } from "../../api/types";
import { Icon } from "../../components/Icon";
import { useLocale } from "../../i18n/Locale";
import { ParticipantRow } from "../participants/ParticipantRow";

// The desktop channel tree (apps/desktop/frontend/src/features/channels/ChannelTree.tsx):
// double-click enters a channel, participants can be dragged to another
// channel with the drag permission, right-click opens a participant's menu.

const participantDragType = "application/x-sonoryx-participant";

function channelGroups(channels: Channel[]) {
  const known = new Set(channels.map((channel) => channel.id));
  const groups = new Map<string, Channel[]>();
  for (const channel of channels) {
    const parent = known.has(channel.parentId) ? channel.parentId : "0";
    groups.set(parent, [...(groups.get(parent) ?? []), channel]);
  }
  for (const group of groups.values()) group.sort((a, b) => a.position - b.position || a.name.localeCompare(b.name));
  return groups;
}

export function ChannelTree({ channels, participants, sessionId, screenOwners, canKick, canBan, canDrag, wakeEnabled, currentID, mutedIDs, onJoin, onMove, onError, onMessage, onWake, query }: {
  channels: Channel[];
  participants: Participant[];
  sessionId: string;
  screenOwners: Set<string>;
  canKick: boolean;
  canBan: boolean;
  canDrag: boolean;
  wakeEnabled: boolean;
  currentID: string;
  mutedIDs: Set<string>;
  onJoin: (id: string) => void;
  onMove: (participantId: string, channelId: string) => void;
  onError: (message: string) => void;
  onMessage: (participant: Participant) => void;
  onWake: (participant: Participant) => void;
  query: string;
}) {
  const { m } = useLocale();
  const [dragging, setDragging] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<string | null>(null);
  const needle = query.trim().toLocaleLowerCase();
  const visibleChannels = useMemo(() => {
    if (!needle) return channels;
    const visible = new Set(channels.filter((channel) => channel.name.toLocaleLowerCase().includes(needle)).map((channel) => channel.id));
    for (const person of participants) if (person.name.toLocaleLowerCase().includes(needle)) visible.add(person.channelId);
    const byID = new Map(channels.map((channel) => [channel.id, channel]));
    for (const id of [...visible]) {
      const seen = new Set<string>();
      let parent = byID.get(id)?.parentId;
      while (parent && parent !== "0" && !seen.has(parent)) {
        seen.add(parent);
        visible.add(parent);
        parent = byID.get(parent)?.parentId;
      }
    }
    return channels.filter((channel) => visible.has(channel.id));
  }, [channels, participants, needle]);
  const groups = useMemo(() => channelGroups(visibleChannels), [visibleChannels]);
  const draggingParticipant = participants.find((person) => person.id === dragging);
  const rendered = new Set<string>();
  const level = (parentID: string, depth: number): ReactNode => (groups.get(parentID) ?? []).map((channel) => {
    if (rendered.has(channel.id)) return null;
    rendered.add(channel.id);
    const members = participants.filter((person) => person.channelId === channel.id);
    const canDrop = canDrag && !!draggingParticipant && draggingParticipant.channelId !== channel.id;
    return <div key={channel.id}>
      <button type="button"
        className={`channel-row ${currentID === channel.id ? "selected current" : ""} ${canDrop && dropTarget === channel.id ? "drop-target" : ""}`}
        style={{ paddingLeft: 14 + depth * 18 }}
        title={canDrop ? m.channels.dropHere : !channel.canJoin ? m.channels.noAccess : channel.topic || undefined}
        aria-current={currentID === channel.id ? "true" : undefined}
        onDragOver={(event) => {
          if (!canDrop) return;
          event.preventDefault();
          event.dataTransfer.dropEffect = "move";
          if (dropTarget !== channel.id) setDropTarget(channel.id);
        }}
        onDragLeave={(event) => {
          if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) {
            setDropTarget((current) => current === channel.id ? null : current);
          }
        }}
        onDrop={(event) => {
          if (!canDrop || !dragging || event.dataTransfer.getData(participantDragType) !== dragging) return;
          event.preventDefault();
          setDropTarget(null);
          setDragging(null);
          onMove(dragging, channel.id);
        }}
        onClick={(event) => {
          // Keyboard activation and taps enter at once; a mouse needs a double-click, as on desktop.
          const pointer = (event.nativeEvent as PointerEvent).pointerType;
          if ((event.detail === 0 || pointer === "touch" || pointer === "pen") && channel.canJoin) onJoin(channel.id);
        }}
        onDoubleClick={() => { if (channel.canJoin) onJoin(channel.id); }}>
        <span className="channel-icon" aria-hidden="true"><Icon name={channel.canJoin ? "sound" : "lock"} /></span>
        <span className="channel-name">{channel.name}</span>
        {mutedIDs.has(channel.id) && <span className="channel-muted" title={m.channels.channelMuted} aria-label={m.channels.channelMuted}><Icon name="bellOff" /></span>}
        <span className="channel-count">{members.length}{channel.maxUsers ? `/${channel.maxUsers}` : ""}</span>
      </button>
      {members.filter((person) => !needle || channel.name.toLocaleLowerCase().includes(needle) || person.name.toLocaleLowerCase().includes(needle)).map((person) =>
        <ParticipantRow key={person.id} participant={person} local={person.id === sessionId} sharingScreen={screenOwners.has(person.id)}
          canKick={canKick} canBan={canBan} canDrag={canDrag} canWake={wakeEnabled && person.channelId === currentID} onWake={onWake}
          depth={depth} onError={onError} onMessage={onMessage}
          onDragStart={(event, source) => {
            if (!canDrag) { event.preventDefault(); return; }
            event.dataTransfer.setData(participantDragType, source.id);
            event.dataTransfer.effectAllowed = "move";
            setDragging(source.id);
          }}
          onDragEnd={() => { setDragging(null); setDropTarget(null); }} />)}
      {level(channel.id, depth + 1)}
    </div>;
  });
  return <div className="channel-tree">{visibleChannels.length ? level("0", 0) : <div className="empty-state">{m.channels.noChannels}</div>}</div>;
}
