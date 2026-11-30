import {useEffect, useState} from "react";
import {Icon} from "../../components/Icon";
import {avatarStyle} from "../../components/avatar";
import {errorText} from "../../locales";
import {useLocale} from "../../locales/Locale";
import type {ParticipantDTO} from "../../api";
import type {ChatStore} from "./chatStore";

// Everyone the account has written with, online or not, newest conversation first.
// The store keeps the list fresh on its five-second cycle; opening the tab asks at once.
export function DialogList({store, participants, active, connected, onOpen}: {
    store: ChatStore; participants: ParticipantDTO[]; active: boolean; connected: boolean;
    onOpen: (userId: string, displayName: string) => void;
}) {
    const {m} = useLocale();
    const [query, setQuery] = useState("");
    useEffect(() => {
        if (active && connected) void store.refreshDialogs();
    }, [store, active, connected]);
    const online = new Map(participants.filter((p) => p.userId && p.userId !== "0").map((p) => [p.userId!, p.displayName]));
    const needle = query.trim().toLocaleLowerCase();
    const dialogs = store.dialogs
        .filter((d) => d.userId !== store.userId)
        .map((d) => ({...d, name: online.get(d.userId) ?? d.displayName, online: online.has(d.userId)}))
        .filter((d) => !needle || d.name.toLocaleLowerCase().includes(needle));
    return <section className="dialog-list" aria-label={m.channels.dialogList}>
        {store.dialogs.length > 0 && <label className="dialog-search"><Icon name="search"/><input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder={m.channels.dialogSearch} aria-label={m.channels.dialogSearch}/></label>}
        {store.dialogError && <div className="chat-error" role="alert">{errorText(store.dialogError, m)}<button onClick={() => void store.refreshDialogs()} disabled={!connected}>{m.chat.retry}</button></div>}
        <div className="dialog-items" role="list">
            {dialogs.map((d) => <div role="listitem" key={d.userId}>
                <button type="button" className={`dialog-item${d.unread ? " has-unread" : ""}`}
                        aria-label={m.channels.openDialog(d.name, d.online, d.unread)} title={d.name} onClick={() => onOpen(d.userId, d.name)}>
                    <span className={`dialog-avatar${d.online ? " is-online" : ""}`} style={avatarStyle(d.name)} aria-hidden="true">{d.name.slice(0, 1).toUpperCase()}</span>
                    <span className="dialog-text" aria-hidden="true"><strong>{d.name}</strong><small>{d.online ? m.chat.online : m.chat.offline}</small></span>
                    {d.unread > 0 && <span className="count-badge" aria-hidden="true">{d.unread > 999 ? "999+" : d.unread}</span>}
                </button>
            </div>)}
        </div>
        {!store.dialogs.length && !store.dialogError && <div className="chat-placeholder">
            <Icon name="chat"/>
            {store.dialogsLoaded ? <><h3>{m.channels.dialogsEmpty}</h3><p>{m.channels.dialogsHint}</p></> : <p>{m.channels.dialogsLoading}</p>}
        </div>}
        {store.dialogs.length > 0 && !dialogs.length && <p className="dialog-none">{m.channels.dialogsNoMatch}</p>}
    </section>;
}
