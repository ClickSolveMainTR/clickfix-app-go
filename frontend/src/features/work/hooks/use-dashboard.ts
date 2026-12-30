"use client";

import { useQuery } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { dashboardService } from "@/features/work/services/dashboard.service";
import type { WorkDashboardDays } from "@/features/work/types";

export type DashboardTarget = {
  scope: "department" | "project";
  uuid: string;
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useDepartmentReport(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: ["tenant", slug, "work", "report", "department", uuid],
    queryFn: () => dashboardService.departmentReport(slug, uuid),
    enabled: Boolean(slug && uuid),
    refetchOnMount: "always",
  });
}

export function useProjectReport(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: ["tenant", slug, "work", "report", "project", uuid],
    queryFn: () => dashboardService.projectReport(slug, uuid),
    enabled: Boolean(slug && uuid),
    refetchOnMount: "always",
  });
}

export function useDashboard(
  { scope, uuid }: DashboardTarget,
  days: WorkDashboardDays,
) {
  const slug = useSlug();
  return useQuery({
    queryKey: ["tenant", slug, "work", "dashboard", scope, uuid, days],
    queryFn: () => dashboardService[scope](slug, uuid, days),
    enabled: Boolean(slug && uuid),
    // The numbers change with work done on other screens.
    refetchOnMount: "always",
  });
}
