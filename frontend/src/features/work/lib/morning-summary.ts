import type { WorkMorningSummaryRequest } from "@/features/work/types";

/** The requests of one project in a morning summary. */
export type MorningSummaryProject = {
  uuid: string;
  name: string;
  private: boolean;
  requests: WorkMorningSummaryRequest[];
};

/**
 * Groups the requests by project, projects by name and requests in the order
 * they came (the oldest first).
 */
export function groupByProject(
  requests: WorkMorningSummaryRequest[],
): MorningSummaryProject[] {
  const projects = new Map<string, MorningSummaryProject>();
  for (const request of requests) {
    let project = projects.get(request.project.uuid);
    if (!project) {
      project = { ...request.project, requests: [] };
      projects.set(request.project.uuid, project);
    }
    project.requests.push(request);
  }
  const out = [...projects.values()];
  for (const project of out) {
    project.requests.sort(
      (a, b) =>
        Date.parse(a.created_at) - Date.parse(b.created_at) ||
        a.number - b.number,
    );
  }
  return out.sort((a, b) => a.name.localeCompare(b.name));
}

/** Only web links are opened; anything else is shown as text. */
export function isWebUrl(url: string) {
  try {
    const { protocol } = new URL(url);
    return protocol === "https:" || protocol === "http:";
  } catch {
    return false;
  }
}

/** An hour range the API accepts: start 0–23, end 1–24, start before end. */
export function validHours(start: number, end: number) {
  return (
    Number.isInteger(start) &&
    Number.isInteger(end) &&
    start >= 0 &&
    start <= 23 &&
    end >= 1 &&
    end <= 24 &&
    start < end
  );
}

/** `9` → `09:00`; `24` is the end of the day. */
export function hourLabel(hour: number) {
  return `${String(hour).padStart(2, "0")}:00`;
}

function intlLocale(locale: string) {
  return locale === "tr" ? "tr-TR" : "en-US";
}

/**
 * The summary's day (`yyyy-MM-dd`, a calendar date in the organization's
 * zone), formatted at noon UTC so no zone shifts it.
 */
export function formatDay(day: string, locale: string) {
  try {
    return new Intl.DateTimeFormat(intlLocale(locale), {
      timeZone: "UTC",
      weekday: "long",
      day: "numeric",
      month: "long",
      year: "numeric",
    }).format(new Date(`${day}T12:00:00Z`));
  } catch {
    return day;
  }
}

/** A moment in the organization's zone, with the weekday. */
export function formatInZone(value: string, timezone: string, locale: string) {
  try {
    return new Intl.DateTimeFormat(intlLocale(locale), {
      timeZone: timezone || "UTC",
      weekday: "short",
      day: "numeric",
      month: "short",
      hour: "2-digit",
      minute: "2-digit",
    }).format(new Date(value));
  } catch {
    return value;
  }
}
