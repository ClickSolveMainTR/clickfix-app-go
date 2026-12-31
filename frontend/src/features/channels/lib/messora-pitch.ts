/**
 * Where the Messora cross-sell is remembered (MCF-4). It is per browser and
 * per organization: dismissing the pitch hides it for 90 days; the campaign
 * hint after connecting is shown once per connection.
 */
export const PITCH_SNOOZE_MS = 90 * 24 * 60 * 60 * 1000;

const pitchKey = (org: string) => `clickfix.messora.pitch_dismissed.${org}`;
const hintKey = (connection: string) =>
  `clickfix.messora.campaign_hint_seen.${connection}`;

function storage(): Storage | null {
  try {
    return typeof window === "undefined" ? null : window.localStorage;
  } catch {
    return null;
  }
}

export function pitchDismissed(org: string, now = Date.now()): boolean {
  const at = Number(storage()?.getItem(pitchKey(org)) ?? 0);
  return at > 0 && now - at < PITCH_SNOOZE_MS;
}

export function dismissPitch(org: string, now = Date.now()) {
  storage()?.setItem(pitchKey(org), String(now));
  notifyPitch();
}

export function campaignHintSeen(connection: string): boolean {
  return storage()?.getItem(hintKey(connection)) === "1";
}

export function markCampaignHintSeen(connection: string) {
  storage()?.setItem(hintKey(connection), "1");
  notifyPitch();
}

// A tiny store so components re-read after a change (useSyncExternalStore).
const listeners = new Set<() => void>();

export function subscribePitch(listener: () => void) {
  listeners.add(listener);
  const onStorage = () => listener();
  if (typeof window !== "undefined") {
    window.addEventListener("storage", onStorage);
  }
  return () => {
    listeners.delete(listener);
    if (typeof window !== "undefined") {
      window.removeEventListener("storage", onStorage);
    }
  };
}

export function notifyPitch() {
  for (const l of listeners) l();
}
