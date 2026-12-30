/** The goals a dashboard shows: a project's own, or a department's and its projects'. */
export function dashboardGoals<
  G extends {
    project: { uuid: string } | null;
    department: { uuid: string } | null;
  },
>(
  goals: G[],
  of: { project: string } | { department: string; projects: string[] },
): G[] {
  return goals.filter((goal) =>
    "project" in of
      ? goal.project?.uuid === of.project
      : goal.department?.uuid === of.department ||
        of.projects.includes(goal.project?.uuid ?? ""),
  );
}

/** Done tasks of those not cancelled, rounded down; null when there is none. */
export function completionRate(report: {
  tasks: number;
  categories: { category: string; tasks: number }[];
}): number | null {
  const of = (name: string) =>
    report.categories.find((c) => c.category === name)?.tasks ?? 0;
  const counted = report.tasks - of("cancelled");
  return counted > 0 ? Math.floor((of("done") * 100) / counted) : null;
}

/** The sprint whose burndown is shown: the active one, else the last closed. */
export function dashboardSprint<
  S extends { status: string; closed_at: string | null },
>(sprints: S[]): S | undefined {
  return (
    sprints.find((s) => s.status === "active") ??
    sprints
      .filter((s) => s.status === "closed")
      .sort((a, b) => (b.closed_at ?? "").localeCompare(a.closed_at ?? ""))[0]
  );
}
