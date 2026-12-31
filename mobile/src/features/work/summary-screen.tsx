import { useQueries } from '@tanstack/react-query';
import { type Href, router, Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';
import { RefreshControl, View } from 'react-native';

import { api, orgHeader, unwrap } from '@/core/api/client';
import { useOrgSlug } from '@/core/api/org';
import { P, useCan } from '@/core/auth/permissions';
import { formatNumber } from '@/core/format';
import { useInboxCounts } from '@/features/inbox/api';
import { useTeamPresence } from '@/features/team/api';
import { Card, Stat } from '@/ui/card';
import { List, ListRow } from '@/ui/list';
import { Screen } from '@/ui/screen';
import { Skeleton } from '@/ui/skeleton';
import { StatusPill } from '@/ui/status-pill';
import { Text } from '@/ui/text';

import { useWorkAvailable, workKeys } from './api';
import {
  useAccessRequestsToDecide,
  useDepartmentOptions,
  usePendingMCPApprovals,
  type WorkDashboard,
} from './manager-api';
import { isDecidable, percentLabel, workloadTotals } from './manager-core';

/** At most this many departments are read for the summary; the dashboards screen opens any of them. */
const MAX_DEPARTMENTS = 10;

/**
 * Manager summary (CF-297): support and work management on one screen.
 * Support: open conversations, breached SLAs and who is online (the numbers
 * the inbox and team status already read). Work management: overdue tasks
 * and the SLA of the requests per department (the department dashboards of
 * the last 7 days, so the server's rule holds: a manager counts everybody,
 * anybody else only their own tasks) and the approvals waiting for the
 * member. A part the member cannot see is not shown.
 */
export function WorkSummaryScreen() {
  const { t } = useTranslation('work');
  const can = useCan();
  const support = can(P.conversationsRead);
  const work = useWorkAvailable();
  const counts = useInboxCounts();
  const presence = useTeamPresence();
  const departments = useDepartmentOptions();
  const access = useAccessRequestsToDecide(work);
  const mcp = usePendingMCPApprovals(work);
  const org = useOrgSlug();

  const shown = departments.options.slice(0, MAX_DEPARTMENTS);
  const boards = useQueries({
    queries: shown.map((d) => ({
      queryKey: [...workKeys.all(org), 'manager', 'dashboard', 'department', d.value, 7] as const,
      enabled: work && !!org,
      staleTime: 60_000,
      queryFn: (): Promise<WorkDashboard> =>
        unwrap(
          api.GET('/v1/work/departments/{uuid}/dashboard', {
            params: { header: orgHeader(), path: { uuid: d.value }, query: { days: 7 } },
          }),
        ),
    })),
  });

  const online = (presence.data?.items ?? []).filter((m) => m.status === 'online').length;
  const pendingAccess = access.data?.total ?? null;
  const pendingMCP = mcp.data ? mcp.data.items.filter((a) => isDecidable(a)).length : null;
  const refreshing =
    counts.isRefetching || access.isRefetching || mcp.isRefetching || boards.some((b) => b.isRefetching);
  const refresh = () =>
    void Promise.all([
      support ? counts.refetch() : null,
      presence.refetch(),
      work ? access.refetch() : null,
      work ? mcp.refetch() : null,
      ...boards.map((b) => b.refetch()),
    ]);

  const overdue = boards.reduce((sum, b) => sum + (b.data ? workloadTotals(b.data.workload).overdue : 0), 0);
  const boardsReady = boards.length > 0 && boards.every((b) => b.data);

  return (
    <>
      <Stack.Screen options={{ title: t('manager.summary_title') }} />
      <Screen refreshControl={<RefreshControl refreshing={refreshing} onRefresh={refresh} />}>
        {support ? (
          <Card title={t('manager.support')} onPress={() => router.navigate('/' as Href)}>
            {counts.data ? (
              <View className="flex-row gap-3">
                <Stat label={t('manager.open_conversations')} value={formatNumber(counts.data.open)} />
                <Stat label={t('manager.sla_breached')} value={formatNumber(counts.data.breached)} />
                <Stat label={t('manager.online')} value={presence.data ? formatNumber(online) : '—'} tone="success" />
              </View>
            ) : (
              <Skeleton className="h-12 w-full" />
            )}
          </Card>
        ) : null}

        {work ? (
          <>
            <Card title={t('manager.approvals_title')} onPress={() => router.push('/more/work-approvals' as Href)}>
              <View className="flex-row gap-3">
                <Stat
                  label={t('manager.access_requests')}
                  value={pendingAccess == null ? '—' : formatNumber(pendingAccess)}
                />
                <Stat label={t('manager.mcp_requests')} value={pendingMCP == null ? '—' : formatNumber(pendingMCP)} />
              </View>
            </Card>

            {departments.allowed && shown.length ? (
              <Card title={t('manager.work_week')}>
                {boardsReady ? (
                  <Stat label={t('manager.overdue_tasks')} value={formatNumber(overdue)} />
                ) : (
                  <Skeleton className="h-12 w-full" />
                )}
                <List>
                  {shown.map((d, i) => {
                    const data = boards[i]?.data;
                    const late = data ? workloadTotals(data.workload).overdue : null;
                    return (
                      <ListRow
                        key={d.value}
                        title={d.label}
                        subtitle={
                          data
                            ? t('manager.department_row', {
                                sla: percentLabel(data.sla.resolution.percent),
                                scope: data.workload_scope === 'all' ? t('manager.scope_all') : t('manager.scope_own'),
                              })
                            : ' '
                        }
                        trailing={
                          late ? <StatusPill label={t('manager.overdue', { count: late })} tone="problem" /> : undefined
                        }
                        onPress={() => router.push('/more/work-dashboards' as Href)}
                        last={i === shown.length - 1}
                      />
                    );
                  })}
                </List>
                {departments.options.length > MAX_DEPARTMENTS ? (
                  <Text variant="footnote" tone="muted">
                    {t('manager.more_departments', { count: departments.options.length - MAX_DEPARTMENTS })}
                  </Text>
                ) : null}
              </Card>
            ) : (
              <Card title={t('manager.work_week')} onPress={() => router.push('/more/my-tasks' as Href)}>
                <Text variant="callout" tone="muted">
                  {t('manager.no_departments')}
                </Text>
              </Card>
            )}
          </>
        ) : null}

        {!support && !work ? (
          <Text variant="callout" tone="muted">
            {t('manager.summary_empty')}
          </Text>
        ) : null}
      </Screen>
    </>
  );
}
