"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { projectsKeys } from "@/features/work/hooks/use-projects";
import { codeMapService } from "@/features/work/services/code-map.service";
import type {
  WorkCodeModuleInput,
  WorkCodeModuleOf,
  WorkCodeRepositoryInput,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Query keys of the code map (CF-292); the map of a project is under projects. */
export const codeMapKeys = {
  all: (slug: string) => ["tenant", slug, "work", "code"] as const,
  settings: (slug: string) => [...codeMapKeys.all(slug), "settings"] as const,
  map: (slug: string, project: string) =>
    [...projectsKeys.all(slug), "code-map", project] as const,
  task: (slug: string, uuid: string) =>
    [...codeMapKeys.all(slug), "task", uuid] as const,
  /** With the project: a request that moves loses its module. */
  request: (slug: string, conversation: string, project: string) =>
    [...codeMapKeys.all(slug), "request", conversation, project] as const,
};

/** The organization has the code map off: nothing of it is shown. */
export function isCodeMapDisabled(error: unknown) {
  return isApiError(error) && error.code === "WORK_CODE_MAP_DISABLED";
}

/** The message of a failed code map request, as an i18n key. */
export function codeMapErrorKey(error: unknown) {
  if (!isApiError(error)) return "common.error_generic";
  switch (error.code) {
    case "WORK_CODE_APP_NOT_INSTALLED":
      return "work.code_map.errors.app_not_installed";
    case "WORK_CODE_REPOSITORY_UNREADABLE":
      return "work.code_map.errors.repository_unreadable";
    case "WORK_CODE_APP_UNAVAILABLE":
      return "work.code_map.errors.app_unavailable";
  }
  if (error.status === 409) return "work.code_map.errors.conflict";
  if (error.isValidation) return "work.code_map.errors.invalid";
  if (error.isForbidden) return "common.error_forbidden";
  if (error.isNotFound) return "work.code_map.errors.not_found";
  return "common.error_generic";
}

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

/** Nothing is asked again after a refusal or while the code map is off. */
function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && error.status < 500) return false;
  return failureCount < 1;
}

export function useCodeMapSettings(enabled = true) {
  const slug = useSlug();
  return useQuery({
    queryKey: codeMapKeys.settings(slug),
    queryFn: () => codeMapService.settings(slug),
    enabled: enabled && Boolean(slug),
    staleTime: 5 * 60_000,
    retry,
  });
}

/** True only once the organization is known to have the code map on. */
export function useCodeMapEnabled(enabled = true) {
  return useCodeMapSettings(enabled).data?.enabled === true;
}

export function useSaveCodeMapSettings() {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (enabled: boolean) =>
      codeMapService.saveSettings(slug, enabled),
    onSuccess: (data) => {
      queryClient.setQueryData(codeMapKeys.settings(slug), data);
      appToast.success(
        t(
          data.enabled
            ? "work.code_map.settings.enabled_toast"
            : "work.code_map.settings.disabled_toast",
        ),
      );
    },
    onError: (error) => appToast.error(t(codeMapErrorKey(error))),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: codeMapKeys.all(slug) });
      void queryClient.invalidateQueries({
        queryKey: [...projectsKeys.all(slug), "code-map"],
      });
    },
  });
}

/** The repository and modules of a project; asked only while the code map is on. */
export function useCodeMap(project: string, enabled = true) {
  const slug = useSlug();
  const on = useCodeMapEnabled(enabled);
  const query = useQuery({
    queryKey: codeMapKeys.map(slug, project),
    queryFn: () => codeMapService.map(slug, project),
    enabled: on && Boolean(slug && project),
    retry,
  });
  return { ...query, on: on && !isCodeMapDisabled(query.error) };
}

/**
 * Runs a code map change. When the code map was turned off meanwhile nothing
 * is shown: the settings are asked again and the code map disappears.
 */
function useCodeMapMutation<V, R>(
  run: (slug: string, variables: V) => Promise<R>,
  options: { project?: string; toast?: boolean } = {},
) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (variables: V) => run(slug, variables),
    onError: (error) => {
      if (isCodeMapDisabled(error)) return;
      if (options.toast) appToast.error(t(codeMapErrorKey(error)));
    },
    onSettled: (_data, error) => {
      if (isCodeMapDisabled(error)) {
        void queryClient.invalidateQueries({
          queryKey: codeMapKeys.settings(slug),
        });
      }
      if (options.project) {
        void queryClient.invalidateQueries({
          queryKey: codeMapKeys.map(slug, options.project),
        });
      }
      // Tasks and requests show the name of their module.
      void queryClient.invalidateQueries({
        queryKey: [...codeMapKeys.all(slug), "task"],
      });
      void queryClient.invalidateQueries({
        queryKey: [...codeMapKeys.all(slug), "request"],
      });
    },
  });
}

/** Errors are left to the form. */
export function useLinkCodeRepository(project: string) {
  return useCodeMapMutation(
    (slug, body: WorkCodeRepositoryInput) =>
      codeMapService.linkRepository(slug, project, body),
    { project },
  );
}

export function useUnlinkCodeRepository(project: string) {
  return useCodeMapMutation(
    (slug) => codeMapService.unlinkRepository(slug, project),
    { project, toast: true },
  );
}

export function useExtractCodeMap(project: string) {
  return useCodeMapMutation((slug) => codeMapService.extract(slug, project), {
    project,
    toast: true,
  });
}

/** Adds a module without `uuid`. Errors are left to the form. */
export function useSaveCodeModule(project: string) {
  return useCodeMapMutation(
    (slug, { uuid, body }: { uuid?: string; body: WorkCodeModuleInput }) =>
      uuid
        ? codeMapService.updateModule(slug, uuid, body)
        : codeMapService.createModule(slug, project, body),
    { project },
  );
}

export function useDeleteCodeModule(project: string) {
  return useCodeMapMutation(
    (slug, uuid: string) => codeMapService.deleteModule(slug, uuid),
    { project, toast: true },
  );
}

/** The module of a task; asked only while the code map is on. */
export function useTaskCodeModule(task: string) {
  const slug = useSlug();
  const on = useCodeMapEnabled();
  const query = useQuery({
    queryKey: codeMapKeys.task(slug, task),
    queryFn: () => codeMapService.taskModule(slug, task),
    enabled: on && Boolean(slug && task),
    retry,
  });
  return { ...query, on: on && !isCodeMapDisabled(query.error) };
}

/** The module of the request of a conversation; asked only while the code map is on. */
export function useRequestCodeModule(conversation: string, project: string) {
  const slug = useSlug();
  const on = useCodeMapEnabled(Boolean(project));
  const query = useQuery({
    queryKey: codeMapKeys.request(slug, conversation, project),
    queryFn: () => codeMapService.requestModule(slug, conversation),
    enabled: on && Boolean(slug && conversation && project),
    retry,
  });
  return { ...query, on: on && !isCodeMapDisabled(query.error) };
}

function useSetModule(
  key: (slug: string) => readonly unknown[],
  run: (slug: string, module: string | null) => Promise<WorkCodeModuleOf>,
) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (module: string | null) => run(slug, module),
    onSuccess: (data) => {
      queryClient.setQueryData(key(slug), data);
      appToast.success(t("work.code_map.module_saved"));
    },
    onError: (error) => {
      if (isCodeMapDisabled(error)) {
        void queryClient.invalidateQueries({
          queryKey: codeMapKeys.settings(slug),
        });
        return;
      }
      appToast.error(t(codeMapErrorKey(error)));
      void queryClient.invalidateQueries({ queryKey: key(slug) });
    },
  });
}

export function useSetTaskCodeModule(task: string) {
  return useSetModule(
    (slug) => codeMapKeys.task(slug, task),
    (slug, module) => codeMapService.setTaskModule(slug, task, module),
  );
}

export function useSetRequestCodeModule(conversation: string, project: string) {
  return useSetModule(
    (slug) => codeMapKeys.request(slug, conversation, project),
    (slug, module) =>
      codeMapService.setRequestModule(slug, conversation, module),
  );
}
