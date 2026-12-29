"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { customersService } from "@/features/work/services/customers.service";
import { projectsService } from "@/features/work/services/projects.service";
import {
  formToProjectInput,
  type ProjectFormValues,
} from "@/features/work/schemas/project-form";
import type {
  ListWorkProjectsParams,
  WorkConfigReplacement,
  WorkProjectCustomerInput,
  WorkProjectDetail,
  WorkEnvironmentMonitorInput,
  WorkProjectEnvironmentInput,
  WorkProjectInput,
  WorkProjectRole,
  WorkTemporaryAccess,
  WorkOutageSettingInput,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";
import { appToast } from "@/providers/toast-provider";

/** Query keys carry the organization slug. */
export const projectsKeys = {
  all: (slug: string) => ["tenant", slug, "work", "projects"] as const,
  list: (slug: string, params: ListWorkProjectsParams) =>
    [...projectsKeys.all(slug), "list", params] as const,
  detail: (slug: string, uuid: string) =>
    [...projectsKeys.all(slug), "detail", uuid] as const,
  members: (slug: string, uuid: string) =>
    [...projectsKeys.detail(slug, uuid), "members"] as const,
  customers: (slug: string, uuid: string) =>
    [...projectsKeys.detail(slug, uuid), "customers"] as const,
};

/** Asking again does not help when access is denied. */
function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
    return false;
  }
  return failureCount < 1;
}

/** Projects the caller may see, sorted by name. */
/** Projects for a combobox, without `except`. */
export function useSearchProjects(except?: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useCallback(
    async (q: string) => {
      const page = await projectsService.list(slug, {
        limit: 20,
        offset: 0,
        q: q || undefined,
      });
      return page.items
        .filter((project) => project.uuid !== except)
        .map((project) => ({
          value: project.uuid,
          label: `${project.key} · ${project.name}`,
          description: project.owner_department.name,
        }));
    },
    [except, slug],
  );
}

export function useProjectsList(params: ListWorkProjectsParams) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { can } = usePermission();

  return useQuery({
    queryKey: projectsKeys.list(slug, params),
    queryFn: () => projectsService.list(slug, params, { silent: true }),
    enabled: Boolean(slug) && can(permissions.tenant.work.access),
    // Keep the rows while paging, but never those of another organization.
    placeholderData: (previous, query) =>
      query?.queryKey[1] === slug ? previous : undefined,
    retry,
  });
}

/** Opens a project. Errors are left to the form, which shows them by field. */
export function useCreateProject() {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkProjectInput) =>
      projectsService.create(slug, body, { silent: true }),
    onSuccess: () => {
      appToast.success(t("work.projects.toast.created"));
      void queryClient.invalidateQueries({ queryKey: projectsKeys.all(slug) });
    },
  });
}

export function useProject(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { can } = usePermission();
  return useQuery({
    queryKey: projectsKeys.detail(slug, uuid),
    queryFn: () => projectsService.get(slug, uuid, { silent: true }),
    enabled: Boolean(slug && uuid) && can(permissions.tenant.work.access),
    retry,
  });
}

export function useProjectMembers(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: projectsKeys.members(slug, uuid),
    queryFn: () => projectsService.members(slug, uuid, { silent: true }),
    enabled: Boolean(slug && uuid),
    retry,
  });
}

/** A change to one project: success toast, then its queries and lists reload. */
function useProjectMutation<V>(
  run: (slug: string, variables: V) => Promise<unknown>,
  toastKey: (variables: V) => string,
) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (variables: V) => run(slug, variables),
    onSuccess: (_, variables) => {
      appToast.success(t(toastKey(variables)));
    },
    // Also after an error: the first of two steps may have been saved.
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: projectsKeys.all(slug) }),
  });
}

/** Saves the general tab. Errors are left to the form. */
export function useUpdateProject(uuid: string) {
  return useProjectMutation(
    async (
      slug,
      {
        project,
        values,
        replacements,
      }: {
        project: WorkProjectDetail;
        values: ProjectFormValues;
        /** Where tasks go that have no match in the new department's list. */
        replacements?: WorkConfigReplacement[];
      },
    ) => {
      const silent = { silent: true };
      await projectsService.update(
        slug,
        uuid,
        { ...formToProjectInput(values), replacements },
        silent,
      );
      const before = project.departments.map((d) => d.uuid).sort();
      const after = values.department_uuids
        .filter((d) => d !== values.owner_department_uuid)
        .sort();
      if (before.join() !== after.join())
        await projectsService.setDepartments(slug, uuid, after, silent);
    },
    () => "work.projects.toast.updated",
  );
}

export function useArchiveProject(uuid: string) {
  return useProjectMutation(
    (slug, archived: boolean) =>
      projectsService.setArchived(slug, uuid, archived),
    (archived) =>
      archived
        ? "work.projects.toast.archived"
        : "work.projects.toast.unarchived",
  );
}

export function useProjectSla(uuid: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: [...projectsKeys.detail(slug, uuid), "sla"],
    queryFn: () => projectsService.sla(slug, uuid),
    enabled: Boolean(slug),
    retry,
  });
}

export const useSetProjectSla = (uuid: string) =>
  useProjectMutation(
    (slug, policy: string | null) => projectsService.setSla(slug, uuid, policy),
    () => "work.project_sla.saved",
  );

export function useSetProjectMember(uuid: string) {
  return useProjectMutation(
    (
      slug,
      {
        user,
        role,
        temporary,
      }: {
        user: string;
        role: WorkProjectRole;
        temporary?: WorkTemporaryAccess;
      },
    ) => projectsService.setMember(slug, uuid, user, role, temporary),
    () => "work.projects.toast.member_saved",
  );
}

export function useRemoveProjectMember(uuid: string) {
  return useProjectMutation(
    (slug, user: string) => projectsService.removeMember(slug, uuid, user),
    () => "work.projects.toast.member_removed",
  );
}

/** Adds or changes an environment. Errors are left to the form. */
export function useSaveEnvironment(project: string) {
  return useProjectMutation(
    (
      slug,
      { uuid, body }: { uuid?: string; body: WorkProjectEnvironmentInput },
    ) =>
      projectsService.saveEnvironment(slug, project, uuid, body, {
        silent: true,
      }),
    () => "work.projects.toast.environment_saved",
  );
}

export function useDeleteEnvironment(project: string) {
  return useProjectMutation(
    (slug, uuid: string) =>
      projectsService.removeEnvironment(slug, project, uuid),
    () => "work.projects.toast.environment_removed",
  );
}

/** Monitors of the environments (TMS-57). */
export function useProjectMonitors(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: [...projectsKeys.all(slug), "monitors", uuid],
    queryFn: () => projectsService.monitors(slug, uuid),
    enabled: Boolean(slug && uuid),
    refetchInterval: 30_000,
    retry,
  });
}

export function useMonitorOptions(uuid: string, enabled: boolean) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: [...projectsKeys.all(slug), "monitor-options", uuid],
    queryFn: () => projectsService.monitorOptions(slug, uuid),
    enabled: enabled && Boolean(slug && uuid),
    retry,
  });
}

/** Errors are left to the form. */
export function useLinkMonitor(project: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      environment,
      body,
    }: {
      environment: string;
      body: WorkEnvironmentMonitorInput;
    }) => projectsService.linkMonitor(slug, project, environment, body),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: projectsKeys.all(slug) }),
  });
}

export function useUnlinkMonitor(project: string) {
  return useProjectMutation(
    (slug, uuid: string) => projectsService.unlinkMonitor(slug, project, uuid),
    () => "work.projects.toast.monitor_unlinked",
  );
}

/** What the monitors reported lately; refreshed while the tab is open. */
export function useMonitorEvents(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: [...projectsKeys.all(slug), "monitor-events", uuid],
    queryFn: () => projectsService.monitorEvents(slug, uuid),
    enabled: Boolean(slug && uuid),
    refetchInterval: 30_000,
    retry,
  });
}

export function useUptimeWebhook(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: [...projectsKeys.all(slug), "uptime-webhook", uuid],
    queryFn: () => projectsService.uptimeWebhook(slug, uuid),
    enabled: Boolean(slug && uuid),
    retry,
  });
}

/** The answer carries the secret, so the card keeps it. */
export function useCreateUptimeWebhook(project: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => projectsService.createUptimeWebhook(slug, project),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: projectsKeys.all(slug) }),
  });
}

export function useDeleteUptimeWebhook(project: string) {
  return useProjectMutation(
    (slug) => projectsService.deleteUptimeWebhook(slug, project),
    () => "work.projects.toast.uptime_webhook_deleted",
  );
}

export function useOutageSetting(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: [...projectsKeys.all(slug), "outage-requests", uuid],
    queryFn: () => projectsService.outageSetting(slug, uuid),
    enabled: Boolean(slug && uuid),
    retry,
  });
}

export function usePutOutageSetting(project: string) {
  return useProjectMutation(
    (slug, body: WorkOutageSettingInput) =>
      projectsService.putOutageSetting(slug, project, body),
    () => "work.projects.toast.outage_requests_saved",
  );
}

export function useDeleteOutageSetting(project: string) {
  return useProjectMutation(
    (slug) => projectsService.deleteOutageSetting(slug, project),
    () => "work.projects.toast.outage_requests_disabled",
  );
}

/** Linked git repositories (TMS-54); the API gives them to managers only. */
export function useProjectRepositories(uuid: string, enabled: boolean) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: [...projectsKeys.all(slug), "repositories", uuid],
    queryFn: () => projectsService.repositories(slug, uuid),
    enabled: enabled && Boolean(slug && uuid),
    retry,
  });
}

/** Errors are left to the form. */
export function useLinkRepository(project: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (repository: string) =>
      projectsService.linkRepository(slug, project, repository),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: projectsKeys.all(slug) }),
  });
}

export function useUnlinkRepository(project: string) {
  return useProjectMutation(
    (slug, uuid: string) =>
      projectsService.unlinkRepository(slug, project, uuid),
    () => "work.projects.toast.repository_unlinked",
  );
}

/** Customers and open invitations; the API gives them to managers only. */
export function useProjectCustomers(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: projectsKeys.customers(slug, uuid),
    queryFn: () => customersService.list(slug, uuid),
    enabled: Boolean(slug && uuid),
    retry,
  });
}

/** Invites a customer by e-mail. Errors are left to the form. */
export function useInviteCustomer(uuid: string) {
  return useProjectMutation(
    (slug, body: WorkProjectCustomerInput) =>
      customersService.invite(slug, uuid, body),
    () => "work.projects.toast.customer_invited",
  );
}

export function useResendCustomerInvitation(uuid: string) {
  return useProjectMutation(
    (slug, customer: string) => customersService.resend(slug, uuid, customer),
    () => "work.projects.toast.customer_resent",
  );
}

export function useRemoveCustomer(uuid: string) {
  return useProjectMutation(
    (slug, customer: string) => customersService.remove(slug, uuid, customer),
    () => "work.projects.toast.customer_removed",
  );
}
