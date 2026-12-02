const key = "sonoryx.web.notify";

export function notificationsEnabled() {
  try { return typeof Notification !== "undefined" && Notification.permission === "granted" && localStorage.getItem(key) === "1"; }
  catch { return false; }
}

export async function setNotifications(enabled: boolean) {
  if (!enabled) {
    localStorage.removeItem(key);
    return false;
  }
  if (typeof Notification === "undefined" || await Notification.requestPermission() !== "granted") return false;
  localStorage.setItem(key, "1");
  return true;
}

export function notifyWhenHidden(title: string, body: string, tag: string) {
  if (document.visibilityState === "visible" || !notificationsEnabled()) return;
  try { new Notification(title, { body, tag, icon: "/sonoryx.svg" }); }
  catch { /* The browser can deny delivery while preserving chat. */ }
}

// Notices of someone entering the channel are off until the user turns them
// on, and they need the message notifications above for the permission.
const memberKey = "sonoryx.web.notify.members";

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

export function notifyMemberJoined(name: string, channelName: string, channelId: string) {
  if (memberNotificationsEnabled()) notifyWhenHidden(name, `Теперь в канале «${channelName}»`, "sonoryx-presence-" + channelId);
}
