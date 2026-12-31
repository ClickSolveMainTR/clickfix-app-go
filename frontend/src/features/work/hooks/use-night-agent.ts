"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { projectsKeys } from "@/features/work/hooks/use-projects";
import { nightAgentService } from "@/features/work/services/night-agent.service";
import type { WorkNightAgentSettingsInput } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Query keys of the night agent (CF-295), under the project. */
export const nightAgentKeys = {
  settings: (slug: string, project: string) =>
    [...projectsKeys.all(slug), "night-agent", project] as const,
  runs: (slug: string, project: string) =>
    [...projectsKeys.all(slug), "night-agent", project, "runs"] as const,
};

const REASONS = new Set([
  "platform_off",
  "pre_analysis_off",
  "no_repository",
  "app_unavailable",
  "app_not_installed",
  "no_write_permission",
  "ai_disabled",
  "ai_project_disabled",
  "no_customer_data",
  "provider_not_approved",
  "start_failed",
  "timeout",
  "budget_reached",
  "no_result",
  "no_change",
  "unsafe_change",
  "pull_request_failed",
  "not_draft",
  "agent_failed",
]);

/** Why the agent cannot run or a run failed, as an i18n key. */
export function nightAgentReasonKey(reason: string | null | undefined) {
  return reason && REASONS.has(reason)
    ? `work.night_agent.reasons.${reason}`
    : "work.night_agent.reasons.other";
}

/** The message of a failed save, as an i18n key. */
export function nightAgentErrorKey(error: unknown) {
  if (!isApiError(error)) return "common.error_generic";
  if (error.code === "WORK_NIGHT_AGENT_UNAVAILABLE")
    return "work.night_agent.errors.unavailable";
  if (error.isValidation) return "work.night_agent.errors.invalid";
  if (error.isForbidden) return "common.error_forbidden";
  return "common.error_generic";
}

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && error.status < 500) return false;
  return failureCount < 1;
}

export function useNightAgentSettings(project: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: nightAgentKeys.settings(slug, project),
    queryFn: () => nightAgentService.settings(slug, project),
    enabled: Boolean(slug && project),
    retry,
  });
}

export function useNightAgentRuns(project: string, enabled: boolean) {
  const slug = useSlug();
  return useQuery({
    queryKey: nightAgentKeys.runs(slug, project),
    queryFn: () => nightAgentService.runs(slug, project),
    enabled: Boolean(slug && project) && enabled,
    retry,
  });
}

export function useSaveNightAgentSettings(project: string) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkNightAgentSettingsInput) =>
      nightAgentService.saveSettings(slug, project, body),
    onSuccess: (data) => {
      queryClient.setQueryData(nightAgentKeys.settings(slug, project), data);
      appToast.success(t("work.night_agent.saved_toast"));
    },
    onError: (error) => {
      appToast.error(t(nightAgentErrorKey(error)));
      void queryClient.invalidateQueries({
        queryKey: nightAgentKeys.settings(slug, project),
      });
    },
  });
}
