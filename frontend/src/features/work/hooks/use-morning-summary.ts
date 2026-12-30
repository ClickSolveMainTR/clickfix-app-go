"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { morningSummaryService } from "@/features/work/services/morning-summary.service";
import type { WorkMorningSummarySettingsInput } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Query keys of the morning summary (CF-296). */
export const morningSummaryKeys = {
  all: (slug: string) => ["tenant", slug, "work", "morning-summary"] as const,
  latest: (slug: string) =>
    [...morningSummaryKeys.all(slug), "latest"] as const,
  settings: (slug: string) =>
    [...morningSummaryKeys.all(slug), "settings"] as const,
};

/** The message of a failed morning summary request, as an i18n key. */
export function morningSummaryErrorKey(error: unknown) {
  if (!isApiError(error)) return "common.error_generic";
  if (error.isValidation) return "work.morning_summary.errors.invalid_hours";
  if (error.isForbidden) return "common.error_forbidden";
  return "common.error_generic";
}

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

/** Nothing is asked again after a refusal. */
function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && error.status < 500) return false;
  return failureCount < 1;
}

/** The latest summary as the caller may see it now. */
export function useMorningSummary() {
  const slug = useSlug();
  return useQuery({
    queryKey: morningSummaryKeys.latest(slug),
    queryFn: () => morningSummaryService.latest(slug),
    enabled: Boolean(slug),
    retry,
  });
}

export function useMorningSummarySettings() {
  const slug = useSlug();
  return useQuery({
    queryKey: morningSummaryKeys.settings(slug),
    queryFn: () => morningSummaryService.settings(slug),
    enabled: Boolean(slug),
    staleTime: 5 * 60_000,
    retry,
  });
}

/**
 * Saves the settings. A refused hour range (400) is left to the card, which
 * shows it next to the hours; every other error is a toast.
 */
export function useSaveMorningSummarySettings() {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkMorningSummarySettingsInput) =>
      morningSummaryService.saveSettings(slug, body),
    onSuccess: (data, body) => {
      queryClient.setQueryData(morningSummaryKeys.settings(slug), data);
      appToast.success(
        t(
          body.enabled === undefined
            ? "work.morning_summary.settings.saved_toast"
            : data.enabled
              ? "work.morning_summary.settings.enabled_toast"
              : "work.morning_summary.settings.disabled_toast",
        ),
      );
    },
    onError: (error, body) => {
      const hours =
        body.start_hour !== undefined || body.end_hour !== undefined;
      if (hours && isApiError(error) && error.isValidation) return;
      appToast.error(t(morningSummaryErrorKey(error)));
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: morningSummaryKeys.all(slug),
      });
    },
  });
}
