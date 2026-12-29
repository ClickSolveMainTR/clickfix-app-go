/** Start and end day of temporary access as picked in a form (`yyyy-MM-dd`). */
export type Period = {
  temporary: boolean;
  /** Empty: starts at once. */
  starts: string;
  ends: string;
};

/** The API allows 30 days; a last day inside them always fits. */
export const MAX_DAYS = 29;
const DEFAULT_DAYS = 7;
const DAY = 24 * 60 * 60 * 1000;

const pad = (value: number) => String(value).padStart(2, "0");

function toDay(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** Local midnight `days` after a day. */
function startOf(day: string, days = 0): Date {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date + days);
}

export function emptyPeriod(now = new Date()): Period {
  return {
    temporary: false,
    starts: "",
    ends: toDay(startOf(toDay(now), DEFAULT_DAYS)),
  };
}

/** The key of what is wrong with the period, or null. */
export function periodProblem(
  period: Period,
  now = new Date(),
): "starts_past" | "ends_before" | "too_long" | null {
  if (!period.temporary) return null;
  const today = toDay(now);
  if (period.starts && period.starts < today) return "starts_past";
  const first = period.starts || today;
  if (!period.ends || period.ends < first) return "ends_before";
  return period.ends > toDay(startOf(first, MAX_DAYS)) ? "too_long" : null;
}

/** The API body: from the start of the first day to the end of the last one. */
export function periodToTemporary(
  period: Period,
  now = new Date(),
): { starts_at: string | null; expires_at: string } | undefined {
  if (!period.temporary) return undefined;
  const later = period.starts > toDay(now) ? startOf(period.starts) : null;
  // A day of 25 hours may push the last day over the limit of the API.
  const limit = (later ?? now).getTime() + 30 * DAY - 1000;
  const end = startOf(period.ends, 1).getTime() - 1000;
  return {
    starts_at: later?.toISOString() ?? null,
    expires_at: new Date(Math.min(end, limit)).toISOString(),
  };
}
