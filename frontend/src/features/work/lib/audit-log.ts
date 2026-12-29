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

/** Filters the records open with, as they are in the address. */
export type AuditRecordsLink = {
  actor?: string;
  from?: string;
  to?: string;
  /** Set: the records about reading the log are shown too. */
  reads?: string;
};

/** The local day (`yyyy-MM-dd`) of an instant. */
function dayOf(instant: string): string {
  const date = new Date(instant);
  const two = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`;
}

/**
 * The query that opens the records of an alarm: those of the person on the
 * days it counted. Only users can be filtered by; a broken chain opens
 * everything.
 */
export function alertRecordsQuery(alert: {
  rule: string;
  actor: { type: string; uuid: string | null } | null;
  first_at: string | null;
  last_at: string | null;
}): string {
  const link: AuditRecordsLink = {};
  if (alert.actor?.type === "user" && alert.actor.uuid) {
    link.actor = alert.actor.uuid;
  }
  if (alert.first_at) link.from = dayOf(alert.first_at);
  if (alert.last_at) link.to = dayOf(alert.last_at);
  if (alert.rule.startsWith("audit_")) link.reads = "1";
  const query = new URLSearchParams(link).toString();
  return query ? `?${query}` : "";
}
