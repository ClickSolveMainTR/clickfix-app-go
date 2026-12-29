import type { WorkSprintDetail } from "@/features/work/types";

const DAY = 86_400_000;

export type BurndownPoint = {
  date: string;
  ideal: number;
  remaining: number | null;
};

/**
 * One point per day of the sprint: what is left (null for days not reached) and
 * the straight line down to zero from the scope of the first day that had any:
 * tasks are often added after the start.
 */
export function burndownSeries(
  { sprint, burndown }: Pick<WorkSprintDetail, "sprint" | "burndown">,
  unit: "tasks" | "points",
): BurndownPoint[] {
  if (burndown.length === 0) return [];
  const value = (day: (typeof burndown)[number]) =>
    unit === "points" ? day.remaining_points : day.remaining_tasks;
  const total = (day: (typeof burndown)[number]) =>
    unit === "points" ? day.total_points : day.total_tasks;
  const planning = burndown.find((day) => total(day) > 0);
  const scope = planning ? total(planning) : 0;
  const byDate = new Map(burndown.map((day) => [day.date, value(day)]));
  const start = Date.parse(sprint.start_date);
  // A late sprint goes on past its planned end.
  const planned = Date.parse(sprint.end_date);
  const last = Math.max(
    planned,
    Date.parse(burndown[burndown.length - 1].date),
  );
  const days = Math.round((planned - start) / DAY) + 1;
  const points: BurndownPoint[] = [];
  for (let at = start, i = 0; at <= last; at += DAY, i++) {
    const date = new Date(at).toISOString().slice(0, 10);
    points.push({
      date,
      ideal: Math.max(0, Math.round(scope * (1 - (i + 1) / days) * 10) / 10),
      remaining: byDate.get(date) ?? null,
    });
  }
  return points;
}
