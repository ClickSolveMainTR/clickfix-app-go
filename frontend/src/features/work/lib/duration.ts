/** "2:05" for 7500 seconds; with `seconds` "2:05:00", for a running timer. */
export function formatDuration(total: number, seconds = false): string {
  const value = Math.max(0, Math.floor(total));
  const pad = (n: number) => String(n).padStart(2, "0");
  const hours = Math.floor(value / 3600);
  const minutes = pad(Math.floor((value % 3600) / 60));
  return seconds
    ? `${hours}:${minutes}:${pad(value % 60)}`
    : `${hours}:${minutes}`;
}

/**
 * The instants of a typed entry: a day (yyyy-MM-dd) and two local times
 * (HH:mm). An end before the start is on the next day.
 */
export function entryRange(day: string, start: string, end: string) {
  const from = new Date(`${day}T${start}`);
  const to = new Date(`${day}T${end}`);
  if (to < from) to.setDate(to.getDate() + 1);
  return { started_at: from.toISOString(), ended_at: to.toISOString() };
}
