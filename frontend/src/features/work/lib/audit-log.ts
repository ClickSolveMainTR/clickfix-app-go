const DAY = /^(\d{4})-(\d{2})-(\d{2})$/;

/** Local midnight `days` after a day (`yyyy-MM-dd`) as an instant. */
function midnight(day: string, days: number): string | undefined {
  const match = DAY.exec(day);
  if (!match) return undefined;
  const [year, month, date] = match.slice(1).map(Number);
  return new Date(year, month - 1, date + days).toISOString();
}

/**
 * The instants of a range of days, both included, in the time zone of the
 * reader: the API counts plain days in UTC. Days in the wrong order are swapped.
 */
export function dayRange(
  from: string,
  to: string,
): { from?: string; to?: string } {
  const [first, last] = from && to && to < from ? [to, from] : [from, to];
  return { from: midnight(first, 0), to: midnight(last, 1) };
}

/** Where the pages after the first one start: the filters and the newest record seen with them. */
export type PageAnchor = { filters: string; seq: number };

/**
 * `max_seq` of a page. Reading the log adds records to it, so later pages stay
 * at the newest record of the first page; the first page always shows the newest.
 */
export function maxSeqOf(
  anchor: PageAnchor | null,
  filters: string,
  offset: number,
): number | undefined {
  return offset > 0 && anchor?.filters === filters ? anchor.seq : undefined;
}
