"use client";

import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { workCalendarService } from "@/features/work/services/calendar.service";

export function useWorkCalendar(from: string, to: string, project?: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: ["tenant", slug, "work", "calendar", project ?? "", from, to],
    queryFn: () => workCalendarService.list(slug, from, to, project),
    enabled: Boolean(slug),
    placeholderData: keepPreviousData,
    // Dates are edited on other screens.
    refetchOnMount: "always",
  });
}
