"use client";

import { useMutation, useQuery } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { summaryService } from "@/features/work/services/summary.service";
import type { WorkSummary, WorkSummaryInput } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/** Asks for a summary in the language of the screen. It costs AI credits, so
 * it only runs when somebody asks. */
export function useAISummary(
  run: (slug: string, body: WorkSummaryInput) => Promise<WorkSummary>,
) {
  const slug = useActiveOrganization().active?.slug ?? "";
  const { locale } = useLocale();
  return useMutation({ mutationFn: () => run(slug, { locale }) });
}

/** What the organization allows AI, for text that belongs to no project. */
export function useWorkAISettings(enabled: boolean) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: ["tenant", slug, "work", "ai", "settings"],
    queryFn: () => summaryService.settings(slug),
    enabled: Boolean(slug) && enabled,
  });
}
