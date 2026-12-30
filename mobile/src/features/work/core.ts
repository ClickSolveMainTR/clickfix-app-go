/**
 * Pure helpers of the work screens (CF-289). Kept free of app imports so they
 * run under `node --test`.
 */

/** Status categories of tasks (backend `model.TaskCategories`). */
export const TASK_CATEGORIES = ['todo', 'in_progress', 'in_review', 'done', 'cancelled'] as const;
export type TaskCategory = (typeof TASK_CATEGORIES)[number];

/** The list filter: `open` is todo, in progress and in review (the API's default). */
export type CategoryFilter = 'open' | TaskCategory;
export const CATEGORY_FILTERS: CategoryFilter[] = ['open', ...TASK_CATEGORIES];

/** Who the tasks of a project are assigned to; `me` and `none` are the API's own values. */
export const ASSIGNEE_FILTERS = ['all', 'me', 'none'] as const;
export type AssigneeFilter = (typeof ASSIGNEE_FILTERS)[number];

export type Tone = 'neutral' | 'progress' | 'done' | 'problem';

/** How a status reads by its category. */
export function categoryTone(category: string | null | undefined): Tone {
  switch (category) {
    case 'in_progress':
    case 'in_review':
      return 'progress';
    case 'done':
      return 'done';
    default:
      return 'neutral';
  }
}

export function isClosed(category: string | null | undefined) {
  return category === 'done' || category === 'cancelled';
}

/** "2026-12-30" → the local day; null for anything else. */
export function parseDay(day: string | null | undefined): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day ?? '');
  if (!m) return null;
  return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
}

/** An open task whose due day is before today. */
export function isOverdue(due: string | null | undefined, category: string | null | undefined, now = new Date()) {
  const day = parseDay(due);
  if (!day || isClosed(category)) return false;
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  return day.getTime() < today.getTime();
}

/** "Ada Yılmaz", or '' for nobody. */
export function personName(p: { name: string; surname: string } | null | undefined) {
  return p ? [p.name, p.surname].filter(Boolean).join(' ') : '';
}

/**
 * The panel path a "desktop only" notice opens: only a work path of the
 * panel, never another origin.
 */
export function desktopPath(raw: unknown): string | null {
  if (typeof raw !== 'string' || !raw.startsWith('/work') || raw.startsWith('//')) return null;
  let url: URL;
  try {
    url = new URL(raw, 'https://panel.invalid');
  } catch {
    return null;
  }
  if (url.origin !== 'https://panel.invalid' || !/^\/work(\/|$)/.test(url.pathname)) return null;
  return url.pathname + url.search;
}

/** A calendar day ("2026-12-30") in the locale, without shifting it by a time zone. */
export function formatDay(day: string | null | undefined, locale: string) {
  if (!parseDay(day)) return '';
  return new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', timeZone: 'UTC' }).format(
    new Date(`${day}T00:00:00Z`),
  );
}
