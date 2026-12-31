/**
 * Pure helpers of the manager screens of work management (CF-297): the
 * dashboards, the summary and the approvals. Kept free of app imports so they
 * run under `node --test`.
 */

/** The periods `GET /v1/work/{projects,departments}/{uuid}/dashboard` takes. */
export const DASHBOARD_DAYS = [7, 30, 90] as const;
export type DashboardDays = (typeof DASHBOARD_DAYS)[number];

type Workload = { open: number; in_progress: number; overdue: number; points: number };

/** The unfinished work of the rows the server returned (all of them for a manager, the caller's own otherwise). */
export function workloadTotals(rows: readonly Workload[]): Workload {
  return rows.reduce(
    (sum, r) => ({
      open: sum.open + r.open,
      in_progress: sum.in_progress + r.in_progress,
      overdue: sum.overdue + r.overdue,
      points: sum.points + r.points,
    }),
    { open: 0, in_progress: 0, overdue: 0, points: 0 },
  );
}

/**
 * The goals of a project, or of a department and its projects: the panel's
 * `dashboardGoals` (`frontend/src/features/work/lib/dashboard.ts`).
 */
export function dashboardGoals<G extends { project: { uuid: string } | null; department: { uuid: string } | null }>(
  goals: readonly G[],
  of: { project: string } | { department: string; projects: readonly string[] },
): G[] {
  return goals.filter((goal) =>
    'project' in of
      ? goal.project?.uuid === of.project
      : goal.department?.uuid === of.department || of.projects.includes(goal.project?.uuid ?? ''),
  );
}

/** Done tasks of those not cancelled, rounded down; null when there is none (the panel's `completionRate`). */
export function completionRate(report: { tasks: number; categories: { category: string; tasks: number }[] }) {
  const of = (name: string) => report.categories.find((c) => c.category === name)?.tasks ?? 0;
  const counted = report.tasks - of('cancelled');
  return counted > 0 ? Math.floor((of('done') * 100) / counted) : null;
}

/** Tasks not done or cancelled. */
export function openTasks(report: { categories: { category: string; tasks: number }[] }) {
  return report.categories
    .filter((c) => c.category !== 'done' && c.category !== 'cancelled')
    .reduce((sum, c) => sum + c.tasks, 0);
}

/**
 * The trend as bars: the latest `max` days of it
 * (a 90 day trend does not fit a phone), labelled by day of month.
 */
export function trendBars(trend: readonly { date: string; open: number; done: number }[], max = 14) {
  return trend
    .slice(-max)
    .map((d) => ({ date: d.date, label: String(Number(d.date.slice(8, 10)) || ''), done: d.done, open: d.open }));
}

/** "%92", or an em dash when no clock ended in the period. */
export function percentLabel(percent: number | null | undefined) {
  return percent == null ? '—' : `%${percent}`;
}

/** A pending MCP request can still be decided until `expires_at`. */
export function isDecidable(approval: { status: string; expires_at: string }, now = new Date()) {
  return approval.status === 'pending' && new Date(approval.expires_at).getTime() > now.getTime();
}

/**
 * The arguments of an MCP call as short "key: value" lines for the approval
 * card (the server already masked e-mail addresses and left personal fields
 * out). Long values are cut, nested ones shown as JSON.
 */
export function argumentLines(args: Record<string, unknown> | null | undefined, max = 6, width = 80) {
  return Object.entries(args ?? {})
    .slice(0, max)
    .map(([k, v]) => {
      const text = typeof v === 'string' ? v : JSON.stringify(v);
      return `${k}: ${text.length > width ? `${text.slice(0, width - 1)}…` : text}`;
    });
}

/**
 * Which way a step-up can be done on the phone: only a password; passkeys
 * and authenticator codes stay on the panel.
 */
export function canStepUpHere(methods: readonly string[] | null | undefined) {
  return !!methods?.includes('password');
}
