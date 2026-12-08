import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { messageFor, post } from "../../api/http";
import type { ChatMessage, ChatTarget, ClientEvent, Dialog, Participant, Send } from "../../api/types";
import { Icon } from "../../components/Icon";
import { avatarStyle } from "../../components/avatar";
import { useFittingTabs } from "../../components/useFittingTabs";
import { useLocale } from "../../i18n/Locale";
import { EventPanel } from "../connection/ConnectionViews";
import { ChatPanel } from "./ChatPanel";
import { channelMuted, notifyWhenHidden } from "./notifications";

// The desktop content pane (apps/desktop/frontend/src/App.tsx, ChannelsPage):
// channel chat, direct conversations and the event log behind one tab bar.

const contentTabs = ["chat", "dialogs", "events"] as const;
type ContentTab = typeof contentTabs[number];
export type DirectChat = { userId: string; name: string };

const preview = (message: ChatMessage, attachment: string) => {
  const text = message.text.replace(/\s+/g, " ").trim();
  if (!text) return `📎 ${attachment}`;
  const characters = [...text];
  return characters.length > 120 ? `${characters.slice(0, 119).join("")}…` : text;
};

export function ChatWorkspace({ channelId, channelName, userId, localName, revision, send, requested, events, participants, connected, hidden, offscreen = false, onUnread }: {
  channelId: string;
  channelName: string;
  userId: string;
  localName: string;
  revision: string;
  send: Send;
  requested?: DirectChat & { at: number };
  events: ClientEvent[];
  participants: Participant[];
  connected: boolean;
  hidden: boolean;
  // offscreen: laid out but slid away on the phone pager; it counts as hidden
  // for unread marks while keeping its place in the track.
  offscreen?: boolean;
  onUnread?: (count: number) => void;
}) {
  const { m } = useLocale();
  const shown = !hidden && !offscreen;
  const [tab, setTab] = useState<ContentTab>("chat");
  const [direct, setDirect] = useState<DirectChat | null>(null);
  const [dialogs, setDialogs] = useState<Dialog[]>([]);
  const [dialogsLoaded, setDialogsLoaded] = useState(false);
  const [dialogError, setDialogError] = useState("");
  const [channelUnread, setChannelUnread] = useState(0);
  const [visible, setVisible] = useState(document.visibilityState === "visible");
  const pendingDialogs = useRef(false);

  useEffect(() => {
    const changed = () => setVisible(document.visibilityState === "visible");
    document.addEventListener("visibilitychange", changed);
    return () => document.removeEventListener("visibilitychange", changed);
  }, []);

  const loadDialogs = useCallback(async () => {
    if (pendingDialogs.current) return;
    pendingDialogs.current = true;
    try {
      const all: Dialog[] = [];
      let cursor = "0";
      for (let page = 0; page < 10; page++) {
        const result = await send({ type: "chat.dialogs", cursor });
        if (!result) break;
        all.push(...(result.dialogs ?? []));
        if (!result.hasMore || result.cursor === cursor) break;
        cursor = result.cursor;
      }
      setDialogs(all);
      setDialogsLoaded(true);
      setDialogError("");
    } catch (reason) {
      setDialogError(messageFor(reason));
    } finally {
      pendingDialogs.current = false;
    }
  }, [send]);

  useEffect(() => {
    if (!connected) return;
    const soon = window.setTimeout(() => void loadDialogs(), 300);
    const clock = window.setInterval(() => void loadDialogs(), 5000);
    return () => { window.clearTimeout(soon); window.clearInterval(clock); };
  }, [connected, loadDialogs, revision]);

  useEffect(() => {
    if (!requested || requested.userId === "0" || requested.userId === userId) return;
    setDirect({ userId: requested.userId, name: requested.name });
    setTab("dialogs");
  }, [requested, userId]);

  useEffect(() => { setChannelUnread(0); }, [channelId]);
  const chatOnScreen = tab === "chat" && shown && visible;
  useEffect(() => { if (chatOnScreen) setChannelUnread(0); }, [chatOnScreen]);

  // New messages ring and notify like the desktop chat store: the channel chat
  // is followed even when another tab is open.
  const channelIncoming = useCallback((message: ChatMessage) => {
    if (!chatOnScreen) setChannelUnread((count) => count + 1);
    if (channelMuted(channelId)) return;
    void post<void>("/api/audio/message-cue", {}).catch(() => undefined);
    notifyWhenHidden(`${message.senderName} · ${channelName}`, preview(message, m.chat.pinAttachment), "sonoryx-chat-" + channelId);
  }, [chatOnScreen, channelId, channelName, m.chat.pinAttachment]);
  const directIncoming = useCallback((message: ChatMessage) => {
    void post<void>("/api/audio/message-cue", {}).catch(() => undefined);
    notifyWhenHidden(m.channels.direct(message.senderName), preview(message, m.chat.pinAttachment), "sonoryx-direct-" + message.senderId);
    void loadDialogs();
  }, [loadDialogs, m]);

  const channelTarget = useMemo<ChatTarget>(() => ({ channelId }), [channelId]);
  const directTarget = useMemo<ChatTarget | undefined>(() => direct ? { userId: direct.userId } : undefined, [direct]);
  const dialogUnread = dialogs.filter((dialog) => dialog.userId !== direct?.userId || tab !== "dialogs").reduce((sum, dialog) => sum + dialog.unread, 0);
  const tabBar = useFittingTabs<HTMLDivElement>([m, channelUnread, dialogUnread]);
  useEffect(() => { onUnread?.(channelUnread + dialogUnread); }, [onUnread, channelUnread, dialogUnread]);
  useEffect(() => () => onUnread?.(0), [onUnread]);
  const onlineName = (id: string) => participants.find((person) => person.userId === id)?.name;
  const backToDialogs = () => {
    setDirect(null);
    void loadDialogs();
    requestAnimationFrame(() => document.getElementById("dialogs-tab")?.focus());
  };
  const keys = (event: KeyboardEvent<HTMLDivElement>) => {
    if ((event.target as HTMLElement).getAttribute("role") !== "tab" || !["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const index = contentTabs.indexOf(tab);
    const next = event.key === "Home" ? contentTabs[0] : event.key === "End" ? contentTabs[contentTabs.length - 1]
      : contentTabs[(index + (event.key === "ArrowRight" ? 1 : -1) + contentTabs.length) % contentTabs.length];
    setTab(next);
    document.getElementById(`${next}-tab`)?.focus();
  };

  return <section id="server-content-pane" className="channel-content" hidden={hidden} data-mobile-page="chat">
    <div className="channel-tabs" role="tablist" aria-label={m.channels.content} onKeyDown={keys}>
      <div className="workspace-primary-tabs" role="presentation" ref={tabBar}>
        <button id="chat-tab" data-main-tab="" role="tab" tabIndex={tab === "chat" ? 0 : -1} aria-selected={tab === "chat"} aria-controls="chat-panel" title={m.channels.chatLong} onClick={() => setTab("chat")}>
          <Icon name="chat" /><span className="tab-label tab-label-long">{m.channels.chatLong}</span><span className="tab-label tab-label-short">{m.channels.chat}</span>
          {channelUnread > 0 && <span className="count-badge">{channelUnread > 999 ? "999+" : channelUnread}</span>}</button>
        <button id="dialogs-tab" data-main-tab="" role="tab" tabIndex={tab === "dialogs" ? 0 : -1} aria-selected={tab === "dialogs"} aria-controls="dialogs-panel" title={m.channels.dialogs}
          onClick={() => { if (tab === "dialogs") setDirect(null); else setTab("dialogs"); }}>
          <Icon name="mail" /><span className="tab-label tab-label-long">{m.channels.dialogs}</span><span className="tab-label tab-label-short">{m.channels.dialogsShort}</span>
          {dialogUnread > 0 && <span className="count-badge">{dialogUnread > 999 ? "999+" : dialogUnread}</span>}</button>
        <span className="tab-separator" aria-hidden="true" />
        <button id="events-tab" className="service-tab" role="tab" tabIndex={tab === "events" ? 0 : -1} aria-selected={tab === "events"} aria-controls="events-panel"
          aria-label={m.channels.events} title={m.channels.events} onClick={() => setTab("events")}><Icon name="history" /><span className="tab-label">{m.channels.events}</span></button>
      </div>
    </div>
    <div id="chat-panel" role="tabpanel" aria-labelledby="chat-tab" hidden={tab !== "chat"}>
      <ChatPanel key={channelId} target={channelTarget} title={m.channels.channelChat(channelName)} userId={userId} localName={localName} revision={revision} send={send}
        active={tab === "chat" && shown} watch connected={connected} onIncoming={channelIncoming} />
    </div>
    <div id="events-panel" role="tabpanel" aria-labelledby="events-tab" hidden={tab !== "events"}><EventPanel events={events} active={tab === "events" && shown} /></div>
    <div id="dialogs-panel" role="tabpanel" aria-labelledby="dialogs-tab" hidden={tab !== "dialogs"}>
      {direct && directTarget
        ? <ChatPanel key={direct.userId} target={directTarget} title={m.channels.direct(onlineName(direct.userId) ?? direct.name)} userId={userId} localName={localName}
          revision={revision} send={send} active={tab === "dialogs" && shown} watch connected={connected} online={!!onlineName(direct.userId)}
          onBack={backToDialogs} onIncoming={directIncoming} />
        : <DialogList dialogs={dialogs} loaded={dialogsLoaded} error={dialogError} userId={userId} participants={participants} connected={connected}
          onRetry={() => void loadDialogs()} onOpen={(dialog) => setDirect(dialog)} />}
    </div>
  </section>;
}

function DialogList({ dialogs, loaded, error, userId, participants, connected, onRetry, onOpen }: {
  dialogs: Dialog[]; loaded: boolean; error: string; userId: string; participants: Participant[]; connected: boolean;
  onRetry: () => void; onOpen: (dialog: DirectChat) => void;
}) {
  const { m } = useLocale();
  const [query, setQuery] = useState("");
  const online = new Map(participants.filter((person) => person.userId !== "0").map((person) => [person.userId, person.name]));
  const needle = query.trim().toLocaleLowerCase();
  const items = dialogs.filter((dialog) => dialog.userId !== userId)
    .map((dialog) => ({ ...dialog, name: online.get(dialog.userId) ?? dialog.name, online: online.has(dialog.userId) }))
    .filter((dialog) => !needle || dialog.name.toLocaleLowerCase().includes(needle));
  return <section className="dialog-list" aria-label={m.channels.dialogList}>
    {dialogs.length > 0 && <label className="dialog-search"><Icon name="search" /><input type="search" value={query} onChange={(event) => setQuery(event.target.value)}
      placeholder={m.channels.dialogSearch} aria-label={m.channels.dialogSearch} /></label>}
    {error && <div className="chat-error" role="alert">{error}<button type="button" onClick={onRetry} disabled={!connected}>{m.chat.retry}</button></div>}
    <div className="dialog-items" role="list">
      {items.map((dialog) => <div role="listitem" key={dialog.userId}>
        <button type="button" className={`dialog-item${dialog.unread ? " has-unread" : ""}`} aria-label={m.channels.openDialog(dialog.name, dialog.online, dialog.unread)}
          title={dialog.name} onClick={() => onOpen({ userId: dialog.userId, name: dialog.name })}>
          <span className={`dialog-avatar${dialog.online ? " is-online" : ""}`} style={avatarStyle(dialog.name)} aria-hidden="true">{dialog.name.slice(0, 1).toUpperCase()}</span>
          <span className="dialog-text" aria-hidden="true"><strong>{dialog.name}</strong><small>{dialog.online ? m.chat.online : m.chat.offline}</small></span>
          {dialog.unread > 0 && <span className="count-badge" aria-hidden="true">{dialog.unread > 999 ? "999+" : dialog.unread}</span>}
        </button>
      </div>)}
    </div>
    {!dialogs.length && !error && <div className="chat-placeholder">
      <Icon name="chat" />
      {loaded ? <><h3>{m.channels.dialogsEmpty}</h3><p>{m.channels.dialogsHint}</p></> : <p>{m.channels.dialogsLoading}</p>}
    </div>}
    {dialogs.length > 0 && !items.length && <p className="dialog-none">{m.channels.dialogsNoMatch}</p>}
  </section>;
}
