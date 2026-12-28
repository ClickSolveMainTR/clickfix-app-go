/** First and last day of a chat review as picked in the form (`yyyy-MM-dd`). */
export type DayRange = { from: string; to: string };

/** The API allows a range of 90 days. */
export const MAX_RANGE_DAYS = 90;
const DAY = 24 * 60 * 60 * 1000;

const pad = (value: number) => String(value).padStart(2, "0");

const toDay = (date: Date) =>
  `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;

/** Local midnight `days` after a day. */
function startOf(day: string, days = 0): Date {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date + days);
}

/** The last week. */
export function defaultRange(now = new Date()): DayRange {
  const today = toDay(now);
  return { from: toDay(startOf(today, -6)), to: today };
}

/** The key of what is wrong with the range, or null. */
export function rangeProblem(
  { from, to }: DayRange,
  now = new Date(),
): "order" | "future" | "too_long" | null {
  if (!from || !to || from > to) return "order";
  if (to > toDay(now)) return "future";
  return from < toDay(startOf(to, 1 - MAX_RANGE_DAYS)) ? "too_long" : null;
}

/** From the start of the first day to the end of the last one, or now. */
export function rangeToApi(
  range: DayRange,
  now = new Date(),
): { from: string; to: string } {
  const to = Math.min(startOf(range.to, 1).getTime(), now.getTime());
  // A day of 25 hours may push the range over the limit of the API.
  const from = Math.max(
    startOf(range.from).getTime(),
    to - MAX_RANGE_DAYS * DAY,
  );
  return { from: new Date(from).toISOString(), to: new Date(to).toISOString() };
}
