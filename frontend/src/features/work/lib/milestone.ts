import type { WorkMilestone } from "@/features/work/types";

/**
 * Share of the linked work that is done, 0 to 100. A project measured in story
 * points counts points, and tasks while none of them has any.
 */
export function milestonePercent(
  m: Pick<WorkMilestone, "tasks" | "done_tasks" | "points" | "done_points">,
  unit: "tasks" | "points",
): number {
  const [done, total] =
    unit === "points" && m.points > 0
      ? [m.done_points, m.points]
      : [m.done_tasks, m.tasks];
  // Rounded down, so 100 means everything.
  return total > 0 ? Math.floor((done * 100) / total) : 0;
}

/** Past its date with work still open. `today` is YYYY-MM-DD. */
export function milestoneOverdue(
  m: Pick<WorkMilestone, "due_date" | "tasks" | "done_tasks">,
  today: string,
): boolean {
  const complete = m.tasks > 0 && m.done_tasks === m.tasks;
  return !complete && m.due_date !== null && m.due_date < today;
}
