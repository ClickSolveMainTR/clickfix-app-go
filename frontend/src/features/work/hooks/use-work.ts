"use client";

import { useQuery } from "@tanstack/react-query";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { workService } from "@/features/work/services/work.service";
import { isApiError } from "@/lib/api/client";
import { usePermission } from "@/providers/permission-provider";

export function useWorkOverview() {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { can } = usePermission();
  const hasAccess = can(permissions.tenant.work.access);

  return useQuery({
    queryKey: ["tenant", slug, "work", "overview"],
    queryFn: () => workService.getOverview(slug, { silent: true }),
    enabled: Boolean(slug) && hasAccess,
    retry: (failureCount, error) => {
      if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
        return false;
      }
      return failureCount < 1;
    },
    staleTime: 60_000,
  });
}
