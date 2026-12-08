import { useSyncExternalStore } from "react";

// Browser notifications stand in for the desktop popups: they show while the
// tab is in the background and only after the user allowed them.
const key = "sonoryx.web.notify";
const memberKey = "sonoryx.web.notify.members";
const mutedKey = "sonoryx.web.mutedChannels";

export function notificationsEnabled() {
  try { return typeof Notification !== "undefined" && Notification.permission === "granted" && localStorage.getItem(key) === "1"; }
  catch { return false; }
}

export async function setNotifications(enabled: boolean) {
  if (!enabled) {
    try { localStorage.removeItem(key); } catch { /* Nothing stored. */ }
    return false;
  }
  if (typeof Notification === "undefined" || await Notification.requestPermission() !== "granted") return false;
  try { localStorage.setItem(key, "1"); } catch { /* The choice lasts for this page. */ }
  return true;
}

export function notifyWhenHidden(title: string, body: string, tag: string) {
  if (document.visibilityState === "visible" || !notificationsEnabled()) return;
  try { new Notification(title, { body, tag, icon: "/sonoryx.svg" }); }
  catch { /* The browser can deny delivery while preserving chat. */ }
}

// Notices of someone entering the channel are off until the user turns them
// on, and they need the message notifications above for the permission.
export function memberNotificationsEnabled() {
  try { return localStorage.getItem(memberKey) === "1"; }
  catch { return false; }
}

export function setMemberNotifications(enabled: boolean) {
  try {
    if (enabled) localStorage.setItem(memberKey, "1");
    else localStorage.removeItem(memberKey);
  } catch { /* The choice then lasts for this page only. */ }
}

// Channels whose chat raises no sound and no notification, as on desktop.
const listeners = new Set<() => void>();
let muted: string[] | undefined;

function readMuted(): string[] {
  if (muted) return muted;
  try {
    const saved = JSON.parse(localStorage.getItem(mutedKey) ?? "[]");
    muted = Array.isArray(saved) ? saved.filter((id): id is string => typeof id === "string").slice(-512) : [];
  } catch { muted = []; }
  return muted;
}

export function channelMuted(channelId: string) {
  return readMuted().includes(channelId);
}

export function setChannelMuted(channelId: string, value: boolean) {
  const next = readMuted().filter((id) => id !== channelId);
  if (value) next.push(channelId);
  muted = next.slice(-512);
  try { localStorage.setItem(mutedKey, JSON.stringify(muted)); } catch { /* The choice lasts for this page. */ }
  for (const listener of listeners) listener();
}

const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener); }; };
const snapshot = () => readMuted().join(",");

export function useMutedChannels(): Set<string> {
  const joined = useSyncExternalStore(subscribe, snapshot);
  return new Set(joined ? joined.split(",") : []);
}
