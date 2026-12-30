"use client";

import Link from "next/link";
import type { ReactNode } from "react";

import { AppChart } from "@/components/charts";
import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { routes } from "@/config/routes";
import { SprintBurndown } from "@/features/work/components/sprint-burndown";
import { useGoals } from "@/features/work/hooks/use-goals";
import { useSprint, useSprints } from "@/features/work/hooks/use-sprints";
import {
  completionRate,
  dashboardGoals,
  dashboardSprint,
} from "@/features/work/lib/dashboard";
import { formatDuration } from "@/features/work/lib/duration";
import type {
  WorkDashboard,
  WorkDepartmentReport,
  WorkProjectReport,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

function Section({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: ReactNode;
}) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        {description ? <CardDescription>{description}</CardDescription> : null}
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  );
}

function Empty({ text }: { text: string }) {
  return <p className="text-muted-foreground text-sm">{text}</p>;
}

/** Current totals of the report (TMS-78). */
export function SummaryCards({
  report,
}: {
  report: WorkProjectReport | WorkDepartmentReport;
}) {
  const { t, locale } = useLocale();
  const rate = completionRate(report);
  const items = [
    { label: t("work.dashboard.summary.tasks"), value: String(report.tasks) },
    {
      label: t("work.dashboard.summary.completion"),
      value: rate === null ? "–" : `%${rate}`,
    },
    ...(report.points === null
      ? []
      : [
          {
            label: t("work.dashboard.summary.points"),
            value: String(report.points),
          },
        ]),
    ...(report.seconds === null
      ? []
      : [
          {
            label: t("work.dashboard.summary.time"),
            value: formatDuration(report.seconds),
          },
        ]),
  ];
  return (
    <div className="space-y-2">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {items.map((item) => (
          <Card key={item.label}>
            <CardHeader>
              <CardDescription>{item.label}</CardDescription>
              <CardTitle className="text-2xl">{item.value}</CardTitle>
            </CardHeader>
          </Card>
        ))}
      </div>
      <p className="text-muted-foreground text-xs">
        {report.refreshed_at
          ? t("work.dashboard.summary.refreshed", {
              at: new Date(report.refreshed_at).toLocaleString(locale),
            })
          : t("work.dashboard.summary.not_refreshed")}
      </p>
    </div>
  );
}

export function TrendCard({ data }: { data: WorkDashboard["trend"] }) {
  const { t } = useLocale();
  return (
    <AppChart
      type="line"
      title={t("work.dashboard.trend.title")}
      description={t("work.dashboard.trend.description")}
      data={data}
      categoryKey="date"
      categoryFormatter={(value) => value.slice(5)}
      height={240}
      config={{
        open: {
          label: t("work.dashboard.trend.open"),
          color: "var(--chart-1)",
        },
        done: {
          label: t("work.dashboard.trend.done"),
          color: "var(--chart-2)",
        },
      }}
      emptyTitle={t("work.dashboard.trend.empty")}
      emptyDescription=""
    />
  );
}

export function SlaCard({ sla }: { sla: WorkDashboard["sla"] }) {
  const { t } = useLocale();
  return (
    <Section
      title={t("work.dashboard.sla.title")}
      description={t("work.dashboard.sla.description")}
    >
      <ul className="space-y-4">
        {(["first_response", "resolution"] as const).map((metric) => {
          const clock = sla[metric];
          return (
            <li key={metric} className="space-y-1">
              <div className="flex items-baseline justify-between gap-2 text-sm">
                <span>{t(`work.dashboard.sla.${metric}`)}</span>
                <span className="text-lg font-semibold">
                  {clock.percent === null ? "–" : `%${clock.percent}`}
                </span>
              </div>
              <Progress value={clock.percent ?? 0} />
              <p className="text-muted-foreground text-xs">
                {clock.percent === null
                  ? t("work.dashboard.sla.empty")
                  : t("work.dashboard.sla.counts", {
                      met: clock.met,
                      breached: clock.breached,
                    })}
              </p>
            </li>
          );
        })}
      </ul>
    </Section>
  );
}

export function WorkloadCard({ dashboard }: { dashboard: WorkDashboard }) {
  const { t } = useLocale();
  const columns = ["open", "in_progress", "overdue", "points"] as const;
  return (
    <Section
      title={t("work.dashboard.workload.title")}
      description={t(
        `work.dashboard.workload.${dashboard.workload_scope === "all" ? "all" : "own"}`,
      )}
    >
      {dashboard.workload.length === 0 ? (
        <Empty text={t("work.dashboard.workload.empty")} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr>
                <th className="py-2 text-left font-medium">
                  {t("work.dashboard.workload.person")}
                </th>
                {columns.map((column) => (
                  <th key={column} className="py-2 pl-3 text-right font-medium">
                    {t(`work.dashboard.workload.${column}`)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {dashboard.workload.map((row) => (
                <tr className="border-t" key={row.user?.uuid ?? "unassigned"}>
                  <td className="py-2">
                    {row.user
                      ? `${row.user.name} ${row.user.surname}`
                      : t("work.dashboard.workload.unassigned")}
                  </td>
                  {columns.map((column) => (
                    <td
                      key={column}
                      className="py-2 pl-3 text-right tabular-nums"
                    >
                      {row[column]}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  );
}

export function GoalsCard({
  of,
}: {
  of: { project: string } | { department: string; projects: string[] };
}) {
  const { t } = useLocale();
  const query = useGoals();
  const goals = dashboardGoals(query.data?.items ?? [], of);
  return (
    <Section title={t("work.dashboard.goals.title")}>
      {query.isError ? (
        <ErrorState
          title={t("work.goals.load_failed")}
          onRetry={() => void query.refetch()}
        />
      ) : !query.data ? (
        <Loading label={t("common.loading")} />
      ) : goals.length === 0 ? (
        <Empty text={t("work.dashboard.goals.empty")} />
      ) : (
        <ul className="space-y-3">
          {goals.map((goal) => (
            <li key={goal.uuid} className="space-y-1">
              <div className="flex items-baseline justify-between gap-2 text-sm">
                <Link href={routes.cms.workGoals} className="break-words">
                  {goal.name}
                </Link>
                <span className="tabular-nums">%{goal.progress}</span>
              </div>
              <Progress value={goal.progress} />
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

export function BurndownCard({ project }: { project: string }) {
  const { t } = useLocale();
  const list = useSprints(project);
  const sprint = dashboardSprint(list.data?.items ?? []);
  const detail = useSprint(sprint?.uuid ?? "");
  const failed = list.isError || detail.isError;
  return (
    <Section
      title={t("work.dashboard.burndown.title")}
      description={sprint?.name}
    >
      {failed ? (
        <ErrorState
          title={t("work.dashboard.load_failed")}
          onRetry={() => {
            void list.refetch();
            if (sprint) void detail.refetch();
          }}
        />
      ) : !list.data || (sprint && !detail.data) ? (
        <Loading label={t("common.loading")} />
      ) : detail.data && sprint ? (
        <SprintBurndown detail={detail.data} unit={list.data.unit} />
      ) : (
        <Empty text={t("work.dashboard.burndown.empty")} />
      )}
    </Section>
  );
}

/** The projects of a department next to each other. */
export function ProjectsCard({
  projects,
  onPick,
}: {
  projects: WorkProjectReport[];
  onPick: (uuid: string) => void;
}) {
  const { t } = useLocale();
  return (
    <Section
      title={t("work.dashboard.projects.title")}
      description={t("work.dashboard.projects.description")}
    >
      {projects.length === 0 ? (
        <Empty text={t("work.dashboard.projects.empty")} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr>
                <th className="py-2 text-left font-medium">
                  {t("work.dashboard.projects.project")}
                </th>
                <th className="py-2 pl-3 text-right font-medium">
                  {t("work.dashboard.summary.tasks")}
                </th>
                <th className="py-2 pl-3 text-right font-medium">
                  {t("work.dashboard.summary.completion")}
                </th>
              </tr>
            </thead>
            <tbody>
              {projects.map((row) => {
                const rate = completionRate(row);
                return (
                  <tr className="border-t" key={row.project.uuid}>
                    <td className="py-2">
                      <button
                        type="button"
                        className="text-left underline-offset-4 hover:underline"
                        onClick={() => onPick(row.project.uuid)}
                      >
                        {row.project.key} · {row.project.name}
                      </button>
                    </td>
                    <td className="py-2 pl-3 text-right tabular-nums">
                      {row.tasks}
                    </td>
                    <td className="py-2 pl-3 text-right tabular-nums">
                      {rate === null ? "–" : `%${rate}`}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  );
}
