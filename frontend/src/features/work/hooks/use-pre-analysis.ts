"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { projectsKeys } from "@/features/work/hooks/use-projects";
import { preAnalysisService } from "@/features/work/services/pre-analysis.service";
import type {
  WorkPreAnalysis,
  WorkPreAnalysisInput,
  WorkPreAnalysisOf,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";
import { appToast } from "@/providers/toast-provider";

/** Query keys of the pre-analysis (CF-293); the setting is under projects. */
export const preAnalysisKeys = {
  all: (slug: string) => ["tenant", slug, "work", "pre-analysis"] as const,
  settings: (slug: string, project: string) =>
    [...projectsKeys.all(slug), "pre-analysis", project] as const,
  /** With the project: a request that moves is analysed in the new one. */
  request: (slug: string, conversation: string, project: string) =>
    [...preAnalysisKeys.all(slug), "request", conversation, project] as const,
  task: (slug: string, task: string) =>
    [...preAnalysisKeys.all(slug), "task", task] as const,
};

/** The message of a failed pre-analysis request, as an i18n key. */
export function preAnalysisErrorKey(error: unknown) {
  if (!isApiError(error)) return "common.error_generic";
  switch (error.code) {
    case "WORK_PRE_ANALYSIS_DISABLED":
      return "work.pre_analysis.errors.disabled";
    case "WORK_PRE_ANALYSIS_RUNNING":
      return "work.pre_analysis.errors.running";
  }
  if (error.isValidation) return "work.pre_analysis.errors.invalid";
  if (error.isForbidden) return "common.error_forbidden";
  if (error.isNotFound) return "work.pre_analysis.errors.not_found";
  return "common.error_generic";
}

/** Why an analysis has no content, as an i18n key. */
export function preAnalysisReasonKey(reason: string | null) {
  switch (reason) {
    case "WORK_AI_DISABLED":
      return "work.pre_analysis.reasons.ai_disabled";
    case "WORK_AI_PROJECT_DISABLED":
      return "work.pre_analysis.reasons.project_disabled";
    case "WORK_AI_CUSTOMER_DATA_DISABLED":
      return "work.pre_analysis.reasons.customer_data_disabled";
    case "WORK_AI_PROVIDER_NOT_APPROVED":
      return "work.pre_analysis.reasons.provider_not_approved";
    case "no_text":
      return "work.pre_analysis.reasons.no_text";
  }
  return "work.pre_analysis.reasons.error";
}

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

/** Nothing is asked again after a refusal. */
function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && error.status < 500) return false;
  return failureCount < 1;
}

/** A pending analysis is made by a worker: it is asked again until it is done. */
const PENDING_POLL = 5_000;

export function usePreAnalysisSettings(project: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: preAnalysisKeys.settings(slug, project),
    queryFn: () => preAnalysisService.settings(slug, project),
    enabled: Boolean(slug && project),
    retry,
  });
}

export function useSavePreAnalysisSettings(project: string) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (enabled: boolean) =>
      preAnalysisService.saveSettings(slug, project, enabled),
    onSuccess: (data) => {
      queryClient.setQueryData(preAnalysisKeys.settings(slug, project), data);
      appToast.success(
        t(
          data.enabled
            ? "work.pre_analysis.settings.enabled_toast"
            : "work.pre_analysis.settings.disabled_toast",
        ),
      );
    },
    onError: (error) => {
      appToast.error(t(preAnalysisErrorKey(error)));
      void queryClient.invalidateQueries({
        queryKey: preAnalysisKeys.settings(slug, project),
      });
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: [...preAnalysisKeys.all(slug), "request"],
      });
    },
  });
}

/** The pre-analysis of the request of a conversation. */
export function useRequestPreAnalysis(conversation: string, project: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: preAnalysisKeys.request(slug, conversation, project),
    queryFn: () => preAnalysisService.ofRequest(slug, conversation),
    enabled: Boolean(slug && conversation && project),
    retry,
    refetchInterval: (query) =>
      query.state.data?.analysis?.status === "pending" ? PENDING_POLL : false,
  });
}

/** The pre-analyses of the requests behind a task; with the inbox permission. */
export function useTaskPreAnalyses(task: string) {
  const slug = useSlug();
  const { can } = usePermission();
  return useQuery({
    queryKey: preAnalysisKeys.task(slug, task),
    queryFn: () => preAnalysisService.ofTask(slug, task),
    enabled:
      Boolean(slug && task) && can(permissions.tenant.conversations.read),
    retry,
  });
}

/**
 * Changes the pre-analysis of a request and keeps what came back. Errors are
 * shown as a toast; the analysis is asked again after a conflict.
 */
function usePreAnalysisMutation<V>(
  conversation: string,
  project: string,
  run: (slug: string, variables: V) => Promise<WorkPreAnalysis>,
  options: { toast?: boolean } = {},
) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  const key = preAnalysisKeys.request(slug, conversation, project);
  return useMutation({
    mutationFn: (variables: V) => run(slug, variables),
    onSuccess: (analysis) => {
      queryClient.setQueryData<WorkPreAnalysisOf>(key, (current) =>
        current ? { ...current, analysis } : current,
      );
    },
    onError: (error) => {
      if (options.toast !== false) {
        appToast.error(t(preAnalysisErrorKey(error)));
      }
      void queryClient.invalidateQueries({ queryKey: key });
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: [...preAnalysisKeys.all(slug), "task"],
      });
    },
  });
}

export function useGeneratePreAnalysis(conversation: string, project: string) {
  return usePreAnalysisMutation(conversation, project, (slug) =>
    preAnalysisService.generate(slug, conversation),
  );
}

/** Errors are left to the form. */
export function useEditPreAnalysis(conversation: string, project: string) {
  return usePreAnalysisMutation(
    conversation,
    project,
    (slug, body: WorkPreAnalysisInput) =>
      preAnalysisService.edit(slug, conversation, body),
    { toast: false },
  );
}

export function useRejectPreAnalysis(conversation: string, project: string) {
  return usePreAnalysisMutation(conversation, project, (slug) =>
    preAnalysisService.reject(slug, conversation),
  );
}
