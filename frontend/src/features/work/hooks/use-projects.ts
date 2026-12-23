"use client";

import { useQuery } from "@tanstack/react-query";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { projectsService } from "@/features/work/services/projects.service";
import type { ListWorkProjectsParams } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { usePermission } from "@/providers/permission-provider";

/** Query keys carry the organization slug. */
export const projectsKeys = {
  all: (slug: string) => ["tenant", slug, "work", "projects"] as const,
  list: (slug: string, params: ListWorkProjectsParams) =>
    [...projectsKeys.all(slug), "list", params] as const,
};

/** Projects the caller may see, sorted by name. */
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
    retry: (failureCount, error) => {
      if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
        return false;
      }
      return failureCount < 1;
    },
  });
}
