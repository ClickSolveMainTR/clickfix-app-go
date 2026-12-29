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

/** "3 hours 30 minutes" in the language of the reader, to the minute. */
export function durationInWords(total: number, locale: string): string {
  const minutes = Math.max(1, Math.round(total / 60));
  const part = (value: number, unit: "hour" | "minute") =>
    new Intl.NumberFormat(locale, {
      style: "unit",
      unit,
      unitDisplay: "long",
    }).format(value);
  return [
    minutes >= 60 ? part(Math.floor(minutes / 60), "hour") : "",
    minutes % 60 ? part(minutes % 60, "minute") : "",
  ]
    .filter(Boolean)
    .join(" ");
}

/** An estimate is not exact to the minute: steps of 5 minutes, at least one. */
export function roundEstimate(seconds: number): number {
  return Math.max(300, Math.round(seconds / 300) * 300);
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
