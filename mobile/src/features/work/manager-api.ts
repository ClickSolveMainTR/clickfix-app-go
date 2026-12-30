import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, orgHeader, unwrap } from '@/core/api/client';
import { useOrgSlug } from '@/core/api/org';
import type { components } from '@/core/api/schema';
import { P, useCan } from '@/core/auth/permissions';

import { workKeys } from './api';
import type { DashboardDays } from './manager-core';

/**
 * The manager side of work management on mobile (CF-297): the dashboards of a
 * department or a project (TMS-78, TMS-79), the goals they count and the
 * approvals waiting for the member. Same endpoints as the panel's
 * `/work/dashboard` and `/work/approvals`; who sees what is decided by the
 * server (a member who does not manage the object gets only their own
 * workload row, `workload_scope: own`).
 */
export type WorkDashboard = components['schemas']['WorkDashboard'];
export type WorkProjectReport = components['schemas']['WorkProjectReport'];
export type WorkDepartmentReport = components['schemas']['WorkDepartmentReport'];
export type WorkGoal = components['schemas']['WorkGoal'];
export type WorkAccessRequest = components['schemas']['WorkAccessRequest'];
export type WorkMCPApproval = components['schemas']['WorkMCPApproval'];

export type DashboardScope = 'department' | 'project';

const keys = {
  departments: (org: string) => [...workKeys.all(org), 'manager', 'departments'] as const,
  report: (org: string, scope: DashboardScope, uuid: string) =>
    [...workKeys.all(org), 'manager', 'report', scope, uuid] as const,
  dashboard: (org: string, scope: DashboardScope, uuid: string, days: number) =>
    [...workKeys.all(org), 'manager', 'dashboard', scope, uuid, days] as const,
  goals: (org: string) => [...workKeys.all(org), 'manager', 'goals'] as const,
  approvals: (org: string) => [...workKeys.all(org), 'manager', 'approvals'] as const,
  access: (org: string) => [...keys.approvals(org), 'access'] as const,
  mcp: (org: string) => [...keys.approvals(org), 'mcp'] as const,
  stepUp: (org: string) => [...workKeys.all(org), 'manager', 'step-up'] as const,
};

/**
 * The departments to pick a dashboard from, as on the panel
 * (`useDepartmentOptions`): only with `tenant.departments.read`; without it
 * the dashboards are opened by project.
 */
export function useDepartmentOptions() {
  const org = useOrgSlug();
  const can = useCan();
  const allowed = can(P.workAccess) && can(P.departmentsRead);
  const query = useQuery({
    queryKey: keys.departments(org),
    enabled: !!org && allowed,
    staleTime: 5 * 60_000,
    queryFn: () =>
      unwrap(api.GET('/v1/tenant/departments', { params: { header: orgHeader(), query: { limit: 100, offset: 0 } } })),
  });
  return {
    allowed,
    query,
    options: (query.data?.items ?? []).map((d) => ({ value: d.uuid, label: d.name })),
  };
}

/** Totals by status category of a project, or of the projects of a department the member sees. */
export function useWorkReport(scope: DashboardScope, uuid: string) {
  const org = useOrgSlug();
  return useQuery<WorkProjectReport | WorkDepartmentReport>({
    queryKey: keys.report(org, scope, uuid),
    enabled: !!org && !!uuid,
    staleTime: 60_000,
    queryFn: () =>
      scope === 'project'
        ? unwrap(api.GET('/v1/work/projects/{uuid}/report', { params: { header: orgHeader(), path: { uuid } } }))
        : unwrap(api.GET('/v1/work/departments/{uuid}/report', { params: { header: orgHeader(), path: { uuid } } })),
  });
}

/** Trend, SLA compliance and workload of the last `days` days. */
export function useWorkDashboard(scope: DashboardScope, uuid: string, days: DashboardDays, enabled = true) {
  const org = useOrgSlug();
  return useQuery<WorkDashboard>({
    queryKey: keys.dashboard(org, scope, uuid, days),
    enabled: !!org && !!uuid && enabled,
    staleTime: 60_000,
    placeholderData: (prev, prevQuery) => (prevQuery?.queryKey[5] === uuid ? prev : undefined),
    queryFn: () => {
      const params = { header: orgHeader(), path: { uuid }, query: { days } };
      return scope === 'project'
        ? unwrap(api.GET('/v1/work/projects/{uuid}/dashboard', { params }))
        : unwrap(api.GET('/v1/work/departments/{uuid}/dashboard', { params }));
    },
  });
}

/** The goals the member sees, with their progress; the dashboard picks those of its object. */
export function useWorkGoals(enabled = true) {
  const org = useOrgSlug();
  return useQuery({
    queryKey: keys.goals(org),
    enabled: !!org && enabled,
    staleTime: 60_000,
    queryFn: () => unwrap(api.GET('/v1/work/goals', { params: { header: orgHeader() } })),
  });
}

/** Requests for access to a project that wait for the member's decision (`box=to_decide`). */
export function useAccessRequestsToDecide(enabled = true) {
  const org = useOrgSlug();
  return useQuery({
    queryKey: keys.access(org),
    enabled: !!org && enabled,
    staleTime: 30_000,
    queryFn: () =>
      unwrap(
        api.GET('/v1/work/access-requests', {
          params: { header: orgHeader(), query: { box: 'to_decide', status: 'pending', limit: 50, offset: 0 } },
        }),
      ),
  });
}

/** The member's own MCP requests still pending: sensitive tools and private projects (TMS-66, TMS-70). */
export function usePendingMCPApprovals(enabled = true) {
  const org = useOrgSlug();
  return useQuery({
    queryKey: keys.mcp(org),
    enabled: !!org && enabled,
    staleTime: 15_000,
    queryFn: () =>
      unwrap(
        api.GET('/v1/work/mcp-approvals', {
          params: { header: orgHeader(), query: { status: 'pending', limit: 50, offset: 0 } },
        }),
      ),
  });
}

/** Approve as asked (role and duration of the request) or reject with a reason shown to the person who asked. */
export function useDecideAccessRequest() {
  const org = useOrgSlug();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { uuid: string; approve: true } | { uuid: string; approve: false; reason: string }) =>
      v.approve
        ? unwrap(
            api.POST('/v1/work/access-requests/{uuid}/approve', {
              params: { header: orgHeader(), path: { uuid: v.uuid } },
              body: {},
            }),
          )
        : unwrap(
            api.POST('/v1/work/access-requests/{uuid}/reject', {
              params: { header: orgHeader(), path: { uuid: v.uuid } },
              body: { reason: v.reason },
            }),
          ),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.access(org) }),
  });
}

/** Approving needs a recent step-up (`403 STEP_UP_REQUIRED`); rejecting does not. */
export function useDecideMCPApproval() {
  const org = useOrgSlug();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { uuid: string; approve: boolean; reason?: string }) =>
      v.approve
        ? unwrap(
            api.POST('/v1/work/mcp-approvals/{uuid}/approve', {
              params: { header: orgHeader(), path: { uuid: v.uuid } },
            }),
          )
        : unwrap(
            api.POST('/v1/work/mcp-approvals/{uuid}/reject', {
              params: { header: orgHeader(), path: { uuid: v.uuid } },
              body: v.reason ? { reason: v.reason } : {},
            }),
          ),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.mcp(org) }),
  });
}

/** Whether the member has a recent step-up and which methods they can use. */
export function useStepUpStatus(enabled: boolean) {
  const org = useOrgSlug();
  return useQuery({
    queryKey: keys.stepUp(org),
    enabled: !!org && enabled,
    staleTime: 0,
    queryFn: () => unwrap(api.GET('/v1/auth/step-up')),
  });
}

/** Confirms the member's password; the grant is kept by the server for the session. */
export function useStepUpPassword() {
  const org = useOrgSlug();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (password: string) => unwrap(api.POST('/v1/auth/step-up/password', { body: { password } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.stepUp(org) }),
  });
}
