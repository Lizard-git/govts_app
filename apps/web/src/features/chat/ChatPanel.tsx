import { memo, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { messageFor } from "../../api/http";
import type { ChatMessage, ChatTarget, Send } from "../../api/types";
import { Icon } from "../../components/Icon";
import { avatarStyle } from "../../components/avatar";
import { useLocale } from "../../i18n/Locale";
import { EMOJI_GROUPS, isEmojiOnly, REACTION_EMOJI } from "../../../../desktop/frontend/src/features/chat/emoji";
import { chatLinkParts, openConfirmedLink, safeChatText } from "./chatLinks";
import { EmojiPopover } from "./EmojiPopover";
import { AttachmentCard, TransferQueue } from "./files";
import { useUploads } from "./useUploads";

// The desktop chat panel (apps/desktop/frontend/src/features/chat/ChatPanel.tsx):
// the same rows, reactions, pins, emoji and composer, fed by the gateway's
// chat commands over the WebSocket.

const bytes = new TextEncoder();

function merge(current: ChatMessage[], incoming: ChatMessage[]) {
  const messages = new Map(current.map((message) => [message.id, message]));
  for (const message of incoming) {
    const previous = messages.get(message.id);
    if (!previous || BigInt(previous.revision) <= BigInt(message.revision)) messages.set(message.id, message);
  }
  return [...messages.values()].sort((a, b) => BigInt(a.id) < BigInt(b.id) ? -1 : 1);
}

function ignoreMiddleClick(event: { button: number; preventDefault: () => void }) {
  if (event.button === 1) event.preventDefault();
}

function ChatMessageText({ text }: { text: string }) {
  return chatLinkParts(safeChatText(text)).map((part, index) => part.href
    ? <a key={index} href={part.href} onPointerDown={ignoreMiddleClick} onMouseDown={ignoreMiddleClick} onAuxClick={ignoreMiddleClick}
      onClick={(event) => { event.preventDefault(); if (event.button !== 0) return; openConfirmedLink(part.href!); }}>{part.text}</a>
    : <span key={index}>{part.text}</span>);
}

const resizeComposer = (input: HTMLTextAreaElement) => {
  input.style.height = "0px";
  const contentHeight = input.scrollHeight + input.offsetHeight - input.clientHeight;
  input.style.height = `${Math.max(36, Math.min(68, contentHeight))}px`;
  input.style.overflowY = contentHeight > 68 ? "auto" : "hidden";
};

const fullDate = (at: number, lang: string) => new Date(at).toLocaleString(lang, { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" });

const ChatMessageRow = memo(function ChatMessageRow({ message, own, connected, menuOpen, pinned, highlighted, onReact, onPin, onOpenMenu, onOpenReactions, onCopy }: {
  message: ChatMessage; own: boolean; connected: boolean; menuOpen: boolean; pinned: boolean; highlighted: boolean;
  onReact: (id: string, emoji: string, mine: boolean) => void; onPin: (id: string, pinned: boolean) => void;
  onOpenMenu: (id: string, button: HTMLElement) => void; onOpenReactions: (id: string, row: HTMLElement, point: { x: number; y: number }) => void;
  onCopy: (text: string) => Promise<boolean>;
}) {
  const { m, htmlLang } = useLocale();
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1500);
    return () => window.clearTimeout(timer);
  }, [copied]);
  const canCopy = !message.deleted && !!message.text.trim();
  const hasMenu = own && !message.deleted;
  const hasPin = connected && !message.deleted;
  return <article data-message-id={message.id} className={`chat-message ${own ? "own" : ""}${message.deleted ? " is-deleted" : ""}${highlighted ? " is-highlighted" : ""}`} onContextMenu={(event) => {
    if (message.deleted || !connected || !event.currentTarget.contains(event.target as Node)) return;
    event.preventDefault();
    onOpenReactions(message.id, event.currentTarget, { x: event.clientX, y: event.clientY });
  }}>
    <span className="chat-author-avatar" style={avatarStyle(message.senderName)} aria-hidden="true">{message.senderName.slice(0, 1).toUpperCase()}</span>
    <div className="chat-message-body">
      <div className="chat-message-meta"><strong className="chat-message-author">{message.senderName}</strong>
        <time title={fullDate(message.sentAtMs, htmlLang)} dateTime={new Date(message.sentAtMs).toISOString()}>{new Date(message.sentAtMs).toLocaleTimeString(htmlLang, { hour: "2-digit", minute: "2-digit" })}</time>
        {message.deleted && <span className="chat-message-deleted">{m.chat.deleted}</span>}
        {pinned && !message.deleted && <span className="chat-message-pin" title={m.chat.pinned} aria-label={m.chat.pinned}><Icon name="pin" /></span>}</div>
      {!message.deleted && message.text && <div className={`chat-message-text${!message.attachmentIds?.length && isEmojiOnly(message.text) ? " chat-emoji is-emoji-only" : ""}`}><ChatMessageText text={message.text} /></div>}
      {!message.deleted && message.attachmentIds?.map((id) => <AttachmentCard key={id} id={id} />)}
      {!message.deleted && !!message.reactions?.length && <div className="chat-reactions" role="group" aria-label={m.chat.reactions}>
        {message.reactions.map((reaction) => <button key={reaction.emoji} className={`chat-reaction${reaction.mine ? " is-mine" : ""}`} type="button" aria-pressed={reaction.mine} disabled={!connected}
          aria-label={m.chat.reactionLabel(reaction.emoji, reaction.count)} title={m.chat.reactionLabel(reaction.emoji, reaction.count)}
          onClick={() => onReact(message.id, reaction.emoji, reaction.mine)}><span className="chat-emoji" aria-hidden="true">{reaction.emoji}</span><span aria-hidden="true">{reaction.count}</span></button>)}
      </div>}
    </div>
    {(canCopy || hasPin || hasMenu) && <div className="chat-message-actions">
      {canCopy && <button className={`chat-message-copy-button${copied ? " is-copied" : ""}`} type="button" title={copied ? m.chat.copied : m.chat.copyText} aria-label={copied ? m.chat.copied : m.chat.copyText}
        onClick={() => void onCopy(safeChatText(message.text)).then(setCopied)}><Icon name={copied ? "check" : "copy"} /></button>}
      {hasPin && <button className={`chat-message-pin-button${pinned ? " is-pinned" : ""}`} type="button" title={pinned ? m.chat.unpin : m.chat.pin} aria-label={pinned ? m.chat.unpin : m.chat.pin} aria-pressed={pinned}
        onClick={() => onPin(message.id, pinned)}><Icon name="pin" /></button>}
      {hasMenu && <button className="chat-message-menu-button" type="button" title={m.chat.actions} aria-label={m.chat.actions} aria-haspopup="menu" aria-expanded={menuOpen}
        onClick={(event) => onOpenMenu(message.id, event.currentTarget)}>⋯</button>}
    </div>}
  </article>;
});

type Pending = { clientId: string; text: string; attachmentIds: string[]; sentAt: number; state: "sending" | "error"; error?: string };

export function ChatPanel({ target, title, userId, localName, revision, send, active, watch, connected, online, onBack, onIncoming }: {
  target: ChatTarget;
  title: string;
  userId: string;
  localName: string;
  revision: string;
  send: Send;
  // active: on screen; watch: kept up to date in the background as well.
  active: boolean;
  watch: boolean;
  connected: boolean;
  online?: boolean;
  onBack?: () => void;
  onIncoming?: (message: ChatMessage) => void;
}) {
  const { m, htmlLang } = useLocale();
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [history, setHistory] = useState({ cursor: "0", hasMore: false });
  const [loaded, setLoaded] = useState(false);
  const [loading, setLoading] = useState(false);
  const [draft, setDraft] = useState("");
  const [pending, setPending] = useState<Pending[]>([]);
  const [error, setError] = useState("");
  const [messageError, setMessageError] = useState("");
  const [pinned, setPinned] = useState<string[]>([]);
  const [pinTexts, setPinTexts] = useState<Map<string, ChatMessage>>(new Map());
  const [menu, setMenu] = useState<{ id: string; x: number; y: number }>();
  const [emojiPanel, setEmojiPanel] = useState<{ anchor: HTMLElement; messageId?: string; point?: { x: number; y: number } }>();
  const [highlighted, setHighlighted] = useState<string>();
  const [newMessages, setNewMessages] = useState(false);
  const [dropActive, setDropActive] = useState(false);
  const [loadAttempt, setLoadAttempt] = useState(0);
  const uploads = useUploads(target, active);
  const changeCursor = useRef("0");
  const messageCursor = useRef("0");
  const historyFloor = useRef("0");
  const readCursor = useRef("0");
  const lifetime = useRef<AbortController>();
  const dirty = useRef(false);
  const updating = useRef(false);
  const lastRefresh = useRef(0);
  const scrollArea = useRef<HTMLDivElement>(null);
  const composer = useRef<HTMLTextAreaElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const menuOrigin = useRef<HTMLElement | null>(null);
  const atBottom = useRef(true);
  const restoreScroll = useRef<{ top: number; height: number }>();
  const composerCaret = useRef<number | null>(null);
  const incoming = useRef(onIncoming);
  incoming.current = onIncoming;
  const closeEmojiPanel = useCallback(() => setEmojiPanel(undefined), []);

  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    setLoaded(false);
    setError("");
    const initial = async () => {
      const watermark = await send({ type: "chat.watermark", ...target });
      if (controller.signal.aborted) return;
      const page = await send({ type: "chat.history", ...target, cursor: "0" });
      if (!page || !watermark || controller.signal.aborted) return;
      changeCursor.current = watermark.cursor;
      messageCursor.current = page.messages.reduce((latest, message) => BigInt(message.id) > BigInt(latest) ? message.id : latest, "0");
      historyFloor.current = page.hasMore ? page.cursor : "0";
      setMessages(page.messages.reverse());
      setHistory(page);
      setLoaded(true);
    };
    void initial().catch((reason) => { if (!controller.signal.aborted) setError(messageFor(reason)); });
    return () => controller.abort();
  }, [send, target, loadAttempt]);

  const refresh = useCallback(async () => {
    const controller = lifetime.current;
    if (!controller || controller.signal.aborted || updating.current) return;
    updating.current = true;
    lastRefresh.current = Date.now();
    // One cue and one notification per sweep, for the newest message, however many pages it read.
    let newest: ChatMessage | undefined;
    try {
      do {
        dirty.current = false;
        let more = false;
        do {
          const cursor = messageCursor.current;
          const page = await send({ type: "chat.history", ...target, cursor, forward: true });
          if (!page || controller.signal.aborted) return;
          if (BigInt(page.cursor) > BigInt(cursor)) messageCursor.current = page.cursor;
          if (page.messages.length) setMessages((current) => merge(current, page.messages));
          const fresh = [...page.messages].reverse().find((message) => !message.deleted && message.senderId !== userId && BigInt(message.id) > BigInt(cursor));
          if (fresh) newest = fresh;
          more = page.hasMore && cursor !== messageCursor.current;
        } while (more);
        do {
          const cursor = changeCursor.current;
          const page = await send({ type: "chat.changes", ...target, cursor });
          if (!page || controller.signal.aborted) return;
          if (BigInt(page.cursor) > BigInt(cursor)) changeCursor.current = page.cursor;
          if (page.messages.length) setMessages((current) => merge(current, page.messages.filter((message) => BigInt(message.id) >= BigInt(historyFloor.current))));
          more = page.hasMore && cursor !== changeCursor.current;
        } while (more);
      } while (dirty.current && !controller.signal.aborted);
      if (newest && !controller.signal.aborted) incoming.current?.(newest);
    } catch (reason) {
      if (!controller.signal.aborted) setError(messageFor(reason));
    } finally {
      updating.current = false;
    }
  }, [send, target, userId]);

  // Pinned IDs follow the chat revision; their texts load when shown.
  useEffect(() => {
    if (!loaded || !watch) return;
    let alive = true;
    const getPins = () => send({ type: "chat.pins", ...target, cursor: "0", forward: true })
      .then((page) => { if (alive) setPinned(page?.pinnedIds ?? []); }).catch(() => undefined);
    const timer = window.setTimeout(() => void getPins(), 200);
    const poll = window.setInterval(() => void getPins(), 10000);
    return () => { alive = false; window.clearTimeout(timer); window.clearInterval(poll); };
  }, [watch, loaded, revision, send, target]);

  const loadPinTexts = useCallback(async () => {
    const found = new Map<string, ChatMessage>();
    let cursor = "0";
    for (let page = 0; page < 20; page++) {
      const result = await send({ type: "chat.pins", ...target, cursor });
      if (!result) break;
      for (const message of result.messages) found.set(message.id, message);
      if (!result.hasMore || cursor === result.cursor) break;
      cursor = result.cursor;
    }
    setPinTexts(found);
  }, [send, target]);
  const pinKey = pinned.join();
  useEffect(() => {
    if (!active || !connected || !pinned.length) return;
    void loadPinTexts().catch(() => undefined);
  }, [active, connected, pinKey, loadPinTexts]);

  useEffect(() => {
    if (!watch || !loaded) return;
    const timer = window.setTimeout(() => { dirty.current = true; void refresh(); }, Math.max(0, lastRefresh.current + 2000 - Date.now()));
    return () => window.clearTimeout(timer);
  }, [watch, loaded, revision, refresh]);

  useEffect(() => {
    if (!watch || !loaded) return;
    const clock = window.setInterval(() => { dirty.current = true; void refresh(); }, 5000);
    return () => window.clearInterval(clock);
  }, [watch, loaded, refresh]);

  // Read marks follow what is actually on screen.
  useEffect(() => {
    if (!active) return;
    const markRead = () => {
      const latest = messages.at(-1)?.id;
      if (!latest || document.visibilityState !== "visible" || !atBottom.current || BigInt(latest) <= BigInt(readCursor.current)) return;
      readCursor.current = latest;
      void send({ type: "chat.read", ...target, cursor: latest }).catch(() => { if (readCursor.current === latest) readCursor.current = "0"; });
    };
    markRead();
    document.addEventListener("visibilitychange", markRead);
    return () => document.removeEventListener("visibilitychange", markRead);
  }, [active, messages, send, target]);

  const lastID = messages.at(-1)?.id;
  useLayoutEffect(() => {
    const element = scrollArea.current;
    if (!active || !element) return;
    if (restoreScroll.current) {
      element.scrollTop = restoreScroll.current.top + element.scrollHeight - restoreScroll.current.height;
      restoreScroll.current = undefined;
    } else if (atBottom.current) {
      element.scrollTop = element.scrollHeight;
    } else if (lastID) {
      setNewMessages(true);
    }
  }, [active, lastID, messages.length, pending.length]);

  useLayoutEffect(() => {
    if (!active || !composer.current) return;
    const input = composer.current;
    resizeComposer(input);
    if (atBottom.current && scrollArea.current) scrollArea.current.scrollTop = scrollArea.current.scrollHeight;
  }, [draft, active]);

  useLayoutEffect(() => {
    if (composerCaret.current === null) return;
    composer.current?.setSelectionRange(composerCaret.current, composerCaret.current);
    composerCaret.current = null;
  }, [draft]);

  useEffect(() => {
    if (!highlighted) return;
    const timer = window.setTimeout(() => setHighlighted(undefined), 1800);
    return () => window.clearTimeout(timer);
  }, [highlighted]);

  useEffect(() => { setMenu(undefined); setEmojiPanel(undefined); }, [active, connected]);
  useEffect(() => {
    if (!menu) return;
    menuRef.current?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus({ preventScroll: true });
    const outside = (event: PointerEvent) => { if (!menuRef.current?.contains(event.target as Node) && !menuOrigin.current?.contains(event.target as Node)) setMenu(undefined); };
    const close = () => setMenu(undefined);
    window.addEventListener("pointerdown", outside);
    window.addEventListener("resize", close);
    document.addEventListener("scroll", close, true);
    return () => { window.removeEventListener("pointerdown", outside); window.removeEventListener("resize", close); document.removeEventListener("scroll", close, true); };
  }, [menu]);

  const loadOlder = useCallback(async () => {
    if (loading || !history.hasMore) return false;
    setLoading(true);
    try {
      const page = await send({ type: "chat.history", ...target, cursor: history.cursor });
      if (!page) return false;
      const element = scrollArea.current;
      if (element) restoreScroll.current = { top: element.scrollTop, height: element.scrollHeight };
      historyFloor.current = page.hasMore ? page.cursor : "0";
      setMessages((current) => merge(current, page.messages));
      setHistory(page);
      return true;
    } catch (reason) {
      setError(messageFor(reason));
      return false;
    } finally {
      setLoading(false);
    }
  }, [history, loading, send, target]);

  const action = useCallback(async (command: Parameters<Send>[0]) => {
    setMenu(undefined);
    setMessageError("");
    try {
      const page = await send(command);
      if (page?.messages.length) setMessages((current) => merge(current, page.messages));
      if (command.type === "chat.pin") {
        setPinned((current) => command.forward ? [command.cursor, ...current.filter((id) => id !== command.cursor)] : current.filter((id) => id !== command.cursor));
      }
    } catch (reason) {
      setMessageError(messageFor(reason));
    }
  }, [send]);
  const react = useCallback((id: string, emoji: string, mine: boolean) => void action({ type: "chat.react", ...target, text: emoji, cursor: id, forward: !mine }), [action, target]);
  const pin = useCallback((id: string, isPinned: boolean) => void action({ type: "chat.pin", ...target, cursor: id, forward: !isPinned }), [action, target]);
  const openMenu = useCallback((id: string, button: HTMLElement) => {
    menuOrigin.current = button;
    const bounds = button.getBoundingClientRect();
    setMenu((current) => current?.id === id ? undefined : { id, x: Math.max(8, Math.min(bounds.right - 228, window.innerWidth - 236)), y: Math.max(8, bounds.bottom + 96 > window.innerHeight ? bounds.top - 88 : bounds.bottom + 4) });
  }, []);
  const openReactions = useCallback((id: string, anchor: HTMLElement, point: { x: number; y: number }) => {
    setMenu(undefined);
    setEmojiPanel({ anchor, messageId: id, point });
  }, []);
  const copyFailed = m.chat.copyFailed;
  const copy = useCallback(async (text: string) => {
    setMessageError("");
    try { await navigator.clipboard.writeText(text); return true; } catch { setMessageError(copyFailed); return false; }
  }, [copyFailed]);

  const reveal = async (id: string) => {
    setMessageError("");
    for (let attempt = 0; attempt < 12; attempt++) {
      const row = scrollArea.current?.querySelector<HTMLElement>(`[data-message-id="${id}"]`);
      if (row) {
        row.scrollIntoView({ block: "center" });
        atBottom.current = false;
        setHighlighted(id);
        return;
      }
      if (!await loadOlder()) break;
      await new Promise((resolve) => requestAnimationFrame(resolve));
    }
    setMessageError(m.chat.pinUnavailable);
  };

  const insertEmoji = (emoji: string) => {
    const input = composer.current;
    const start = input?.selectionStart ?? draft.length, end = input?.selectionEnd ?? draft.length;
    const next = draft.slice(0, start) + emoji + draft.slice(end);
    if (bytes.encode(next).length > 1000) return;
    composerCaret.current = start + emoji.length;
    setDraft(next);
  };

  const size = bytes.encode(draft).length;
  const ready = uploads.ready;
  const valid = (draft.trim().length > 0 || ready.length > 0) && size <= 1000 && ready.length === uploads.uploads.length;
  const submit = async (retry?: Pending) => {
    if (!connected) return;
    const text = retry ? retry.text : draft.trim();
    const attachmentIds = retry ? retry.attachmentIds : ready;
    if (!retry && !valid) return;
    const entry: Pending = retry ? { ...retry, state: "sending", error: undefined } : { clientId: crypto.randomUUID().replaceAll("-", ""), text, attachmentIds, sentAt: Date.now(), state: "sending" };
    setPending((current) => [...current.filter((item) => item.clientId !== entry.clientId), entry]);
    if (!retry) {
      setDraft("");
      uploads.clearSent(attachmentIds);
      setEmojiPanel(undefined);
    }
    atBottom.current = true;
    try {
      const page = await send({ type: "chat.send", ...target, text, clientId: entry.clientId, attachmentIds });
      if (page) setMessages((current) => merge(current, page.messages));
      setPending((current) => current.filter((item) => item.clientId !== entry.clientId));
    } catch (reason) {
      setPending((current) => current.map((item) => item.clientId === entry.clientId ? { ...item, state: "error", error: messageFor(reason) } : item));
    }
  };

  const pinnedSet = new Set(pinned);
  const reactionMessage = emojiPanel?.messageId ? messages.find((message) => message.id === emojiPanel.messageId && !message.deleted) : undefined;
  const menuMessage = menu ? messages.find((message) => message.id === menu.id && !message.deleted) : undefined;
  return <section className={`chat-panel${dropActive ? " file-drop-target-active" : ""}`} aria-label={title}
    data-file-drop-target={uploads.enabled ? "" : undefined} data-drop-hint={m.files.dropHint}
    onDragEnter={(event) => { if (uploads.enabled && event.dataTransfer.types.includes("Files")) setDropActive(true); }}
    onDragLeave={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDropActive(false); }}
    onDragOver={(event) => { if (uploads.enabled && event.dataTransfer.types.includes("Files")) event.preventDefault(); }}
    onDrop={(event) => {
      event.preventDefault();
      setDropActive(false);
      if (uploads.enabled && connected && event.dataTransfer.files.length) uploads.add(event.dataTransfer.files);
    }}
    onPaste={(event) => {
      if (uploads.enabled && connected && event.clipboardData.files.length) {
        event.preventDefault();
        uploads.add(event.clipboardData.files);
      }
    }}>
    {target.userId && <header className="chat-heading">
      {onBack && <button className="chat-back" type="button" aria-label={m.channels.backToDialogs} title={m.channels.backToDialogs} onClick={onBack}><Icon name="arrowLeft" /></button>}
      <strong title={title}>{title}</strong><span>{online ? m.chat.online : m.chat.offline}</span>
    </header>}
    {active && pinned.length > 0 && <PinnedMessages pinned={pinned} texts={pinTexts} connected={connected} onReveal={(id) => void reveal(id)} onCopy={copy}
      onUnpin={(id) => pin(id, true)} />}
    {error && <div className="chat-error" role="alert">{error}<button type="button" disabled={!connected} onClick={() => {
      setError("");
      if (loaded) { dirty.current = true; void refresh(); } else setLoadAttempt((value) => value + 1);
    }}>{m.chat.retry}</button></div>}
    {messageError && <div className="chat-error" role="alert">{messageError}</div>}
    <div ref={scrollArea} className="chat-history" aria-label={m.chat.history} onScroll={(event) => {
      const node = event.currentTarget;
      atBottom.current = node.scrollHeight - node.scrollTop - node.clientHeight < 40;
      if (atBottom.current) setNewMessages(false);
      if (connected && node.scrollTop < 20 && node.scrollHeight > node.clientHeight && history.hasMore && !loading) void loadOlder();
    }}>
      <div className="chat-history-content">
        {history.hasMore && <button type="button" className="chat-older" disabled={!connected || loading} onClick={() => void loadOlder()}>{m.chat.older}</button>}
        {!loaded && <div className="chat-placeholder"><Icon name="chat" /><p>{error ? m.chat.waiting : m.chat.loading}</p></div>}
        {loaded && !messages.length && !pending.length && <div className="chat-placeholder">{m.chat.empty}</div>}
        {messages.map((message) => <ChatMessageRow key={message.id} message={message} own={message.senderId === userId} connected={connected}
          menuOpen={menu?.id === message.id} pinned={pinnedSet.has(message.id)} highlighted={highlighted === message.id}
          onReact={react} onPin={pin} onOpenMenu={openMenu} onOpenReactions={openReactions} onCopy={copy} />)}
        {pending.map((item) => <article key={item.clientId} className="chat-message own pending">
          <time dateTime={new Date(item.sentAt).toISOString()}>{fullDate(item.sentAt, htmlLang)}</time>{" "}<strong>{localName}</strong>{": "}<ChatMessageText text={item.text} />{" "}
          {item.attachmentIds.length ? <span>📎 {item.attachmentIds.length}</span> : null}
          {item.state === "sending" ? <span className="chat-send-status" role="status" aria-label={m.chat.sending} title={m.chat.sending}>…</span>
            : <button type="button" disabled={!connected} title={item.error} aria-label={m.chat.retrySend(item.error ?? "")} onClick={() => void submit(item)}>{m.chat.retry}</button>}
        </article>)}
      </div>
    </div>
    {newMessages && <button type="button" className="chat-new" onClick={() => {
      atBottom.current = true;
      if (scrollArea.current) scrollArea.current.scrollTop = scrollArea.current.scrollHeight;
      setNewMessages(false);
    }}>{m.chat.jump}</button>}
    <div className="chat-compose-area">
      {active && <TransferQueue uploads={uploads} />}
      {uploads.error && <div className="chat-error" role="alert">{uploads.error}</div>}
      <div className={`chat-composer${uploads.enabled ? " has-attachments" : ""}`}>
        {uploads.enabled && <>
          <input type="file" multiple hidden ref={fileInput} onChange={(event) => {
            if (event.currentTarget.files) uploads.add(event.currentTarget.files);
            event.currentTarget.value = "";
          }} />
          <button className="chat-attach-button" type="button" aria-label={m.files.attach} title={`${m.files.attach}\n${m.files.originalMetadata}`}
            disabled={!connected || uploads.uploads.length >= 4} onClick={() => fileInput.current?.click()}><Icon name="attachment" /></button>
        </>}
        <div className={`chat-input${size >= 800 ? " has-counter" : ""}`}>
          <textarea ref={composer} rows={1} aria-label={m.chat.message} title={m.chat.composerHint} value={draft}
            onChange={(event) => setDraft(event.target.value)}
            onKeyDown={(event) => { if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void submit(); } }} />
          {!draft && <span className="chat-input-placeholder" aria-hidden="true">{connected ? m.chat.placeholder : m.chat.draftWaiting}</span>}
          {size >= 800 && <small className={size > 1000 ? "is-over-limit" : ""} title={m.chat.bytes}>{size}/1000</small>}
          <button className="chat-emoji-button" type="button" title={m.chat.emoji} aria-label={m.chat.emoji} aria-haspopup="dialog" aria-expanded={!!emojiPanel && !emojiPanel.messageId}
            onClick={(event) => { const anchor = event.currentTarget; setEmojiPanel((current) => current && !current.messageId ? undefined : { anchor }); }}><Icon name="smile" /></button>
        </div>
        <button className="chat-send-button" type="button" disabled={!connected || !valid} title={m.chat.send} aria-label={m.chat.send} onClick={() => void submit()}><Icon name="send" /></button>
      </div>
    </div>
    {emojiPanel && !emojiPanel.messageId && active && <EmojiPopover anchor={emojiPanel.anchor} label={m.chat.emoji} className="is-composer" closeOnScroll={false} onClose={closeEmojiPanel}>
      {EMOJI_GROUPS.map((group) => <section key={group.id} className="chat-emoji-group" aria-label={m.chat.emojiGroups[group.id]}>
        <h4>{m.chat.emojiGroups[group.id]}</h4>
        <div>{group.emoji.map((emoji) => <button key={emoji} className="chat-emoji" type="button" onClick={(event) => {
          insertEmoji(emoji);
          if (event.detail > 0) composer.current?.focus({ preventScroll: true });
        }}>{emoji}</button>)}</div>
      </section>)}
    </EmojiPopover>}
    {emojiPanel?.messageId && reactionMessage && active && <EmojiPopover anchor={emojiPanel.anchor} label={m.chat.addReaction} point={emojiPanel.point} className="is-reaction" closeOnScroll onClose={closeEmojiPanel}>
      {REACTION_EMOJI.map((emoji) => {
        const mine = !!reactionMessage.reactions?.some((reaction) => reaction.emoji === emoji && reaction.mine);
        return <button key={emoji} className={`chat-emoji${mine ? " is-mine" : ""}`} type="button" aria-pressed={mine} onClick={() => {
          react(reactionMessage.id, emoji, mine);
          setEmojiPanel(undefined);
        }}>{emoji}</button>;
      })}
    </EmojiPopover>}
    {menu && menuMessage && active && createPortal(<div ref={menuRef} id="chat-message-actions" tabIndex={-1} className="chat-context-menu" role="menu" aria-label={m.chat.actions}
      style={{ left: menu.x, top: menu.y }} onKeyDown={(event) => {
        if (event.key === "Escape" || event.key === "Tab") { event.preventDefault(); setMenu(undefined); menuOrigin.current?.focus(); }
      }}>
      {menuMessage.senderId === userId && <button className="is-danger" type="button" role="menuitem" disabled={!connected}
        onClick={() => { void action({ type: "chat.delete", ...target, cursor: menu.id }); menuOrigin.current?.focus(); }}>{m.chat.deleteMessage}</button>}
    </div>, document.body)}
  </section>;
}

// The bar shows the latest pin; the list below it holds every pin, the latest first.
function PinnedMessages({ pinned, texts, connected, onReveal, onCopy, onUnpin }: {
  pinned: string[]; texts: Map<string, ChatMessage>; connected: boolean;
  onReveal: (id: string) => void; onCopy: (text: string) => Promise<boolean>; onUnpin: (id: string) => void;
}) {
  const { m, htmlLang } = useLocale();
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState<string>();
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(undefined), 1500);
    return () => window.clearTimeout(timer);
  }, [copied]);
  useEffect(() => {
    if (!open) return;
    const outside = (event: PointerEvent) => { if (!root.current?.contains(event.target as Node)) setOpen(false); };
    window.addEventListener("pointerdown", outside);
    return () => window.removeEventListener("pointerdown", outside);
  }, [open]);
  const preview = (message?: ChatMessage) => {
    if (!message) return m.chat.loading;
    const text = safeChatText(message.text).replace(/\s+/g, " ").trim();
    return text || `📎 ${m.chat.pinAttachment}`;
  };
  const copyButton = (id: string) => {
    const message = texts.get(id);
    return !!message?.text.trim() && <button className={`chat-pin-icon-button${copied === id ? " is-copied" : ""}`} type="button" title={copied === id ? m.chat.copied : m.chat.copyText}
      aria-label={copied === id ? m.chat.copied : m.chat.copyText} onClick={() => void onCopy(safeChatText(message.text)).then((done) => { if (done) setCopied(id); })}>
      <Icon name={copied === id ? "check" : "copy"} /></button>;
  };
  const reveal = (id: string) => { setOpen(false); onReveal(id); };
  const latest = pinned[0], message = texts.get(latest);
  return <div ref={root} className={`chat-pins${open ? " is-open" : ""}`}>
    <div className="chat-pin-bar">
      <button className="chat-pin-current" type="button" title={m.chat.pinJump} disabled={!connected} onClick={() => reveal(latest)}>
        <Icon name="pin" />
        <span className="chat-pin-summary">
          <strong>{pinned.length > 1 ? m.chat.pinnedCount(pinned.length) : m.chat.pinned}</strong>
          <span className="chat-pin-preview">{message && <b>{message.senderName}: </b>}{preview(message)}</span>
        </span>
      </button>
      {copyButton(latest)}
      <button className="chat-pin-icon-button chat-pin-toggle" type="button" title={open ? m.chat.hidePins : m.chat.showPins} aria-label={open ? m.chat.hidePins : m.chat.showPins}
        aria-expanded={open} onClick={() => setOpen((value) => !value)}><Icon name="chevronDown" /></button>
    </div>
    {open && <ul className="chat-pin-list" aria-label={m.chat.pinnedList}>
      {pinned.map((id) => {
        const entry = texts.get(id);
        return <li key={id} className="chat-pin-item">
          <button className="chat-pin-item-main" type="button" title={m.chat.pinJump} disabled={!connected} onClick={() => reveal(id)}>
            <span className="chat-pin-item-meta">{entry && <><strong>{entry.senderName}</strong><time dateTime={new Date(entry.sentAtMs).toISOString()}>{new Date(entry.sentAtMs).toLocaleString(htmlLang, { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" })}</time></>}</span>
            <span className="chat-pin-item-text">{preview(entry)}</span>
          </button>
          {copyButton(id)}
          <button className="chat-pin-icon-button" type="button" title={m.chat.unpin} aria-label={m.chat.unpin} disabled={!connected} onClick={() => onUnpin(id)}><Icon name="close" /></button>
        </li>;
      })}
    </ul>}
  </div>;
}
