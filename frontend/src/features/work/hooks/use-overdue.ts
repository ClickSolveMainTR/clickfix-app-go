"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { overdueService } from "@/features/work/services/overdue.service";
import type { WorkOverdueSettingsInput } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Query keys of the overdue task notices (CF-297). */
export const overdueKeys = {
  settings: (slug: string) =>
    ["tenant", slug, "work", "overdue-notices", "settings"] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useOverdueSettings() {
  const slug = useSlug();
  return useQuery({
    queryKey: overdueKeys.settings(slug),
    queryFn: () => overdueService.settings(slug),
    enabled: Boolean(slug),
    staleTime: 5 * 60_000,
    retry: (failureCount, error) =>
      !(isApiError(error) && error.status < 500) && failureCount < 1,
  });
}

export function useSaveOverdueSettings() {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkOverdueSettingsInput) =>
      overdueService.saveSettings(slug, body),
    onSuccess: (data) => {
      queryClient.setQueryData(overdueKeys.settings(slug), data);
      appToast.success(
        t(
          data.enabled
            ? "work.overdue.settings.enabled_toast"
            : "work.overdue.settings.disabled_toast",
        ),
      );
    },
    onError: (error) => {
      appToast.error(
        t(
          isApiError(error) && error.isForbidden
            ? "common.error_forbidden"
            : "common.error_generic",
        ),
      );
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: overdueKeys.settings(slug),
      });
    },
  });
}
