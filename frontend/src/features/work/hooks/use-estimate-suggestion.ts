"use client";

import { useMutation, useQuery } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { estimationService } from "@/features/work/services/estimation.service";
import type { WorkEstimateInput } from "@/features/work/types";

/** Whether AI works on a project; the button is hidden until that is known. */
export function useProjectAI(project: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: ["tenant", slug, "work", "ai", project],
    queryFn: () => estimationService.ai(slug, project),
    enabled: Boolean(slug && project),
  });
}

/** Every call costs AI credits, so it only runs when somebody asks. */
export function useSuggestEstimate(project: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useMutation({
    mutationFn: (body: WorkEstimateInput) =>
      estimationService.suggest(slug, project, body),
  });
}
