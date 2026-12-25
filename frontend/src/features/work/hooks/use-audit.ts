"use client";

import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { tenantMembersKeys } from "@/features/tenant-members/hooks/use-tenant-members";
import { tenantMembersService } from "@/features/tenant-members/services/tenant-members.service";
import { auditService } from "@/features/work/services/audit.service";
import type { WorkAuditFilters } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { download } from "@/lib/utils/format";
import { usePermission } from "@/providers/permission-provider";

const MEMBERS = { limit: 100, offset: 0, sort: "name" };

const keys = (slug: string) => ["tenant", slug, "work", "audit"] as const;

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

/** The log names private projects and their members: both permissions are needed. */
export function useMayReadAudit() {
  const { can } = usePermission();
  return (
    can(permissions.tenant.work.admin) && can(permissions.tenant.audit.read)
  );
}

/** Asking again does not help when access is denied. */
function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
    return false;
  }
  return failureCount < 1;
}

/** One page of the log. A new `refresh` asks again. */
export function useAuditLog(
  params: Parameters<typeof auditService.list>[1],
  refresh: number,
) {
  const slug = useSlug();
  const may = useMayReadAudit();
  return useQuery({
    queryKey: [...keys(slug), "list", params, refresh],
    queryFn: () => auditService.list(slug, params),
    enabled: Boolean(slug) && may,
    placeholderData: keepPreviousData,
    retry,
  });
}

export function useAuditLogFacets() {
  const slug = useSlug();
  const may = useMayReadAudit();
  return useQuery({
    queryKey: [...keys(slug), "facets"],
    queryFn: () => auditService.facets(slug),
    enabled: Boolean(slug) && may,
    staleTime: 60_000,
    retry,
  });
}

/**
 * Checks the hash chain once each time the page opens, and again on `refetch`.
 * It reads the whole log and is recorded, so nothing else starts it.
 */
export function useAuditVerification() {
  const slug = useSlug();
  const may = useMayReadAudit();
  return useQuery({
    queryKey: [...keys(slug), "verify"],
    queryFn: () => auditService.verify(slug),
    enabled: Boolean(slug) && may,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
}

export function useAuditLogExport() {
  const slug = useSlug();
  return useMutation({
    mutationFn: async (filters: WorkAuditFilters) => {
      const { blob, filename } = await auditService.export(slug, filters);
      download(blob, filename ?? `work-audit-${slug}.csv`);
    },
  });
}

/** People to filter by; none without the permission to list members. */
export function useAuditPeople() {
  const slug = useSlug();
  const { can } = usePermission();
  return useQuery({
    queryKey: tenantMembersKeys.list(slug, MEMBERS),
    queryFn: () => tenantMembersService.list(slug, MEMBERS),
    enabled: Boolean(slug) && can(permissions.tenant.members.read),
  });
}
