"use client";

import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { accessService } from "@/features/work/services/access.service";
import type {
  ListWorkAccessRequestsParams,
  WorkAccessApproval,
  WorkAccessRejection,
  WorkAccessRequestInput,
  WorkBreakGlassInput,
  WorkCustomRoleCreateInput,
  WorkRoleRef,
  WorkRoleScope,
  WorkTemporaryAccess,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";
import { appToast } from "@/providers/toast-provider";

const silent = { silent: true };

/** Query keys carry the organization slug. */
export const accessKeys = {
  work: (slug: string) => ["tenant", slug, "work"] as const,
  all: (slug: string) => [...accessKeys.work(slug), "access"] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

/** Asking again does not help when access is denied. */
export function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
    return false;
  }
  return failureCount < 1;
}

/** The projects a person can view, and why. */
export function useMemberAccess(
  user: string,
  params: { limit: number; offset: number; q?: string; archived?: boolean },
) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "member", user, params],
    queryFn: () => accessService.member(slug, user, params, silent),
    enabled: Boolean(slug && user),
    // Keep the rows while paging, but never those of another person.
    placeholderData: (previous, query) =>
      query?.queryKey[1] === slug && query.queryKey[5] === user
        ? previous
        : undefined,
    retry,
  });
}

export function useScopeRoles(scope: WorkRoleScope) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "roles", scope.type, scope.uuid],
    queryFn: () => accessService.roles(slug, scope, silent),
    enabled: Boolean(slug && scope.uuid),
    retry,
  });
}

/** Custom roles of a department; none without one. */
export function useCustomRoles(department: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "custom-roles", department],
    queryFn: () => accessService.customRoles(slug, department, silent),
    enabled: Boolean(slug && department),
    retry,
  });
}

/** Which permissions the caller may put into a role of the department. */
export function useCustomRoleMeta(department: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "custom-role-meta", department],
    queryFn: () => accessService.customRoleMeta(slug, department, silent),
    enabled: Boolean(slug && department),
    retry,
  });
}

/**
 * A change of access: success toast, then everything of the module reloads,
 * because the caller may see and do other things now.
 */
export function useAccessMutation<V>(
  run: (slug: string, variables: V) => Promise<unknown>,
  toastKey: string,
) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (variables: V) => run(slug, variables),
    onSuccess: () => {
      appToast.success(t(toastKey));
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: accessKeys.work(slug) }),
  });
}

export function useGrantRole() {
  return useAccessMutation(
    (
      slug,
      { ref, temporary }: { ref: WorkRoleRef; temporary?: WorkTemporaryAccess },
    ) => accessService.grant(slug, ref, temporary),
    "work.access.toast.granted",
  );
}

export function useRevokeRole() {
  return useAccessMutation(
    (slug, ref: WorkRoleRef) => accessService.revoke(slug, ref),
    "work.access.toast.revoked",
  );
}

/** Errors are left to the form. */
export function useSaveCustomRole(department: string) {
  return useAccessMutation(
    (
      slug,
      { uuid, body }: { uuid?: string; body: WorkCustomRoleCreateInput },
    ) => accessService.saveCustomRole(slug, department, uuid, body, silent),
    "work.access.toast.role_saved",
  );
}

export function useDeleteCustomRole() {
  return useAccessMutation(
    (slug, uuid: string) => accessService.removeCustomRole(slug, uuid),
    "work.access.toast.role_deleted",
  );
}

/** Whether break-glass access concerns the caller at all. */
export function useMayBreakGlass() {
  const { can } = usePermission();
  return (
    can(permissions.tenant.work.breakGlass) ||
    can(permissions.tenant.work.admin)
  );
}

export function useBreakGlassList(params: { limit: number; offset: number }) {
  const slug = useSlug();
  const may = useMayBreakGlass();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "break-glass", params],
    queryFn: () => accessService.breakGlass(slug, params, silent),
    enabled: Boolean(slug) && may,
    placeholderData: keepPreviousData,
    // It may be ended by somebody else, and ends by itself.
    refetchInterval: 60_000,
    retry,
  });
}

/** The caller's own open break-glass access. It lasts four hours at most, so it is among the newest. */
export function useOpenBreakGlass() {
  const { user } = useAuth();
  const query = useBreakGlassList({ limit: 100, offset: 0 });
  return query.data?.items.find(
    (item) => item.status === "active" && item.user.uuid === user?.uuid,
  );
}

/** Errors are left to the form. */
export function useStartBreakGlass() {
  return useAccessMutation(
    (slug, body: WorkBreakGlassInput) =>
      accessService.openBreakGlass(slug, body, silent),
    "work.access.toast.break_glass_opened",
  );
}

export function useEndBreakGlass() {
  return useAccessMutation(
    (slug, uuid: string) => accessService.closeBreakGlass(slug, uuid),
    "work.access.toast.break_glass_closed",
  );
}

/** Requests for access to projects: the caller's own, or those to decide on. */
export function useAccessRequests(params: ListWorkAccessRequestsParams) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "requests", params],
    queryFn: () => accessService.accessRequests(slug, params, silent),
    enabled: Boolean(slug),
    // Keep the rows while paging, but never those of another organization.
    placeholderData: (previous, query) =>
      query?.queryKey[1] === slug ? previous : undefined,
    // Others ask and decide at any time.
    refetchInterval: 60_000,
    retry,
  });
}

/** Errors are left to the form. */
export function useRequestAccess() {
  return useAccessMutation(
    (
      slug,
      { project, body }: { project: string; body: WorkAccessRequestInput },
    ) => accessService.requestAccess(slug, project, body, silent),
    "work.approvals.toast.sent",
  );
}

/** Errors are left to the form. */
export function useApproveAccess() {
  return useAccessMutation(
    (slug, { uuid, body }: { uuid: string; body: WorkAccessApproval }) =>
      accessService.approveRequest(slug, uuid, body, silent),
    "work.approvals.toast.approved",
  );
}

/** Errors are left to the form. */
export function useRejectAccess() {
  return useAccessMutation(
    (slug, { uuid, body }: { uuid: string; body: WorkAccessRejection }) =>
      accessService.rejectRequest(slug, uuid, body, silent),
    "work.approvals.toast.rejected",
  );
}

export function useCancelAccessRequest() {
  return useAccessMutation(
    (slug, uuid: string) => accessService.cancelRequest(slug, uuid),
    "work.approvals.toast.cancelled",
  );
}
