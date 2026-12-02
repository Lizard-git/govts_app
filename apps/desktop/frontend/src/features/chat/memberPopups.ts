const memberPopupsKey = "sonoryx.memberPopups";

// The popup about someone entering the local channel is off until the user
// turns it on. The setting stays on this computer, like muted channels.
export function loadMemberPopups(): boolean {
    try { return localStorage.getItem(memberPopupsKey) === "true"; }
    catch { return false; }
}

export function saveMemberPopups(enabled: boolean): void {
    try { localStorage.setItem(memberPopupsKey, String(enabled)); } catch { /* Session choice survives. */ }
}
