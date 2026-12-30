import { Stack } from 'expo-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { RefreshControl, View } from 'react-native';

import { formatNumber } from '@/core/format';
import { Card, Stat } from '@/ui/card';
import { BarChart } from '@/ui/charts';
import { Chips } from '@/ui/chips';
import { EmptyState } from '@/ui/empty-state';
import { List, ListRow } from '@/ui/list';
import { QueryState } from '@/ui/query-state';
import { Screen } from '@/ui/screen';
import { Select } from '@/ui/select';
import { StatusPill } from '@/ui/status-pill';
import { Text } from '@/ui/text';

import { useWorkAvailable, useWorkProjects } from './api';
import { personName } from './core';
import {
  type DashboardScope,
  useDepartmentOptions,
  useWorkDashboard,
  useWorkGoals,
  useWorkReport,
  type WorkDashboard,
  type WorkDepartmentReport,
  type WorkProjectReport,
} from './manager-api';
import {
  completionRate,
  DASHBOARD_DAYS,
  type DashboardDays,
  dashboardGoals,
  openTasks,
  percentLabel,
  trendBars,
  workloadTotals,
} from './manager-core';

/**
 * Work dashboards (CF-297): the panel's `/work/dashboard`
 * (`frontend/src/features/work/components/dashboard-page.tsx`) for a
 * department or a project: totals, task trend, SLA compliance, workload by
 * person and goal progress. The server decides whose workload is shown: all
 * of it for who manages the department or project, the member's own row for
 * everybody else. Burndown and export stay on the panel.
 */
export function WorkDashboardsScreen() {
  const { t } = useTranslation('work');
  const available = useWorkAvailable();
  const departments = useDepartmentOptions();
  const projects = useWorkProjects();
  const [picked, setPicked] = useState<DashboardScope | null>(null);
  const [department, setDepartment] = useState<string | null>(null);
  const [project, setProject] = useState<string | null>(null);
  const [days, setDays] = useState<DashboardDays>(30);

  const scope: DashboardScope = departments.allowed ? (picked ?? 'department') : 'project';
  const projectOptions = (projects.data?.items ?? []).map((p) => ({ value: p.uuid, label: `${p.key} ${p.name}` }));
  const uuid =
    scope === 'department'
      ? (department ?? departments.options[0]?.value ?? '')
      : (project ?? projectOptions[0]?.value ?? '');

  const report = useWorkReport(scope, uuid);
  const dashboard = useWorkDashboard(scope, uuid, days);
  const refreshing = report.isRefetching || dashboard.isRefetching;
  const refresh = () => void Promise.all([report.refetch(), dashboard.refetch()]);

  if (!available)
    return (
      <>
        <Stack.Screen options={{ title: t('manager.dashboards_title') }} />
        <Screen>
          <EmptyState icon="chart" title={t('manager.unavailable')} />
        </Screen>
      </>
    );

  return (
    <>
      <Stack.Screen options={{ title: t('manager.dashboards_title') }} />
      <Screen refreshControl={<RefreshControl refreshing={refreshing} onRefresh={refresh} />}>
        {departments.allowed ? (
          <Chips<DashboardScope>
            value={scope}
            onChange={setPicked}
            options={(['department', 'project'] as const).map((s) => ({ value: s, label: t(`manager.scope_${s}`) }))}
          />
        ) : null}
        {scope === 'department' ? (
          <Select<string>
            label={t('manager.department')}
            value={uuid || null}
            options={departments.options}
            onChange={setDepartment}
            placeholder={t('manager.pick_department')}
            searchable={departments.options.length > 8}
          />
        ) : (
          <Select<string>
            label={t('manager.project')}
            value={uuid || null}
            options={projectOptions}
            onChange={setProject}
            placeholder={t('manager.pick_project')}
            searchable={projectOptions.length > 8}
          />
        )}
        <Chips<string>
          value={String(days)}
          onChange={(v) => setDays(Number(v) as DashboardDays)}
          options={DASHBOARD_DAYS.map((d) => ({ value: String(d), label: t('manager.days', { count: d }) }))}
        />
        {!uuid ? (
          <EmptyState icon="chart" title={t(`manager.choose_${scope}`)} />
        ) : (
          <QueryState query={report}>
            {(r) => (
              <QueryState query={dashboard}>
                {(d) => (
                  <DashboardBody
                    report={r}
                    dashboard={d}
                    of={
                      'projects' in r
                        ? { department: uuid, projects: r.projects.map((p) => p.project.uuid) }
                        : { project: uuid }
                    }
                    onPickProject={(next) => {
                      setProject(next);
                      setPicked('project');
                    }}
                  />
                )}
              </QueryState>
            )}
          </QueryState>
        )}
      </Screen>
    </>
  );
}

function DashboardBody({
  report,
  dashboard,
  of,
  onPickProject,
}: {
  report: WorkProjectReport | WorkDepartmentReport;
  dashboard: WorkDashboard;
  of: { project: string } | { department: string; projects: string[] };
  onPickProject: (uuid: string) => void;
}) {
  const { t } = useTranslation('work');
  const rate = completionRate(report);
  const bars = trendBars(dashboard.trend);
  const totals = workloadTotals(dashboard.workload);
  return (
    <View className="gap-4">
      <Card title={t('manager.summary')}>
        <View className="flex-row gap-3">
          <Stat label={t('manager.tasks')} value={formatNumber(report.tasks)} />
          <Stat label={t('manager.open')} value={formatNumber(openTasks(report))} />
          <Stat label={t('manager.completion')} value={percentLabel(rate)} tone="success" />
        </View>
      </Card>

      <Card title={t('manager.trend')}>
        {bars.some((b) => b.done || b.open) ? (
          <>
            <BarChart
              data={bars.map((b) => ({ label: b.label, value: b.done }))}
              format={(v) => formatNumber(v)}
              summary={t('manager.trend_summary', {
                values: bars.map((b) => `${b.date} ${b.done}`).join(', '),
              })}
            />
            <Text variant="footnote" tone="muted">
              {t('manager.trend_hint', {
                open: formatNumber(bars[bars.length - 1]?.open ?? 0),
              })}
            </Text>
          </>
        ) : (
          <Text variant="callout" tone="muted">
            {t('manager.trend_empty')}
          </Text>
        )}
      </Card>

      <Card title={t('manager.sla')}>
        <View className="flex-row gap-3">
          <Stat label={t('manager.first_response')} value={percentLabel(dashboard.sla.first_response.percent)} />
          <Stat label={t('manager.resolution')} value={percentLabel(dashboard.sla.resolution.percent)} />
        </View>
        <Text variant="footnote" tone="muted">
          {t('manager.sla_counts', {
            met: dashboard.sla.first_response.met + dashboard.sla.resolution.met,
            breached: dashboard.sla.first_response.breached + dashboard.sla.resolution.breached,
          })}
        </Text>
      </Card>

      <Card title={t('manager.workload')}>
        <Text variant="footnote" tone="muted">
          {dashboard.workload_scope === 'all' ? t('manager.workload_all') : t('manager.workload_own')}
        </Text>
        {dashboard.workload.length === 0 ? (
          <Text variant="callout" tone="muted">
            {t('manager.workload_empty')}
          </Text>
        ) : (
          <List>
            {dashboard.workload.map((row, i) => (
              <ListRow
                key={row.user?.uuid ?? 'nobody'}
                title={row.user ? personName(row.user) : t('tasks.unassigned')}
                subtitle={t('manager.workload_row', {
                  open: row.open,
                  in_progress: row.in_progress,
                })}
                trailing={
                  row.overdue > 0 ? (
                    <StatusPill label={t('manager.overdue', { count: row.overdue })} tone="problem" />
                  ) : undefined
                }
                last={i === dashboard.workload.length - 1}
              />
            ))}
          </List>
        )}
        {dashboard.workload.length > 1 ? (
          <Text variant="footnote" tone="muted">
            {t('manager.workload_total', { open: totals.open, overdue: totals.overdue })}
          </Text>
        ) : null}
      </Card>

      {'projects' in report && report.projects.length ? (
        <Card title={t('manager.projects')}>
          <List>
            {report.projects.map((p, i) => (
              <ListRow
                key={p.project.uuid}
                title={`${p.project.key} ${p.project.name}`}
                subtitle={t('manager.project_row', { open: openTasks(p), tasks: p.tasks })}
                trailing={<Text variant="footnote">{percentLabel(completionRate(p))}</Text>}
                onPress={() => onPickProject(p.project.uuid)}
                last={i === report.projects.length - 1}
              />
            ))}
          </List>
        </Card>
      ) : null}

      <GoalsCard of={of} />
    </View>
  );
}

function GoalsCard({ of }: { of: { project: string } | { department: string; projects: string[] } }) {
  const { t } = useTranslation('work');
  const query = useWorkGoals();
  return (
    <Card title={t('manager.goals')}>
      <QueryState query={query} rows={2}>
        {(data) => {
          const goals = dashboardGoals(data.items, of);
          return goals.length === 0 ? (
            <Text variant="callout" tone="muted">
              {t('manager.goals_empty')}
            </Text>
          ) : (
            <View className="gap-3">
              {goals.map((goal) => (
                <View
                  key={goal.uuid}
                  className="gap-1.5"
                  accessible
                  accessibilityLabel={`${goal.name}, ${percentLabel(goal.progress)}`}>
                  <View className="flex-row items-baseline justify-between gap-2">
                    <Text variant="callout" className="shrink" numberOfLines={2}>
                      {goal.name}
                    </Text>
                    <Text variant="footnote" className="tabular-nums">
                      {percentLabel(goal.progress)}
                    </Text>
                  </View>
                  <View className="h-1.5 overflow-hidden rounded-full bg-muted">
                    <View
                      className="h-full rounded-full bg-primary"
                      style={{ width: `${Math.max(0, Math.min(100, goal.progress))}%` }}
                    />
                  </View>
                </View>
              ))}
            </View>
          );
        }}
      </QueryState>
    </Card>
  );
}
