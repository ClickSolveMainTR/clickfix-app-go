"use client";

import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { tasksKeys } from "@/features/work/hooks/use-tasks";
import { requestErrorKey } from "@/features/work/lib/request-errors";
import { requestsService } from "@/features/work/services/requests.service";
import type {
  ListWorkRequestsParams,
  WorkRequestInput,
  WorkRequestPatch,
  WorkRequestRuleInput,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const requestsKey = (slug: string) =>
  ["tenant", slug, "work", "requests"] as const;

export const requestTasksKey = (slug: string, uuid: string) =>
  [...requestsKey(slug), "tasks", uuid] as const;

const useSlug = () => useActiveOrganization().active?.slug ?? "";

/** A page of the requests of a project (TMS-46). */
export function useRequestsList(
  project: string,
  params: ListWorkRequestsParams,
) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...requestsKey(slug), "list", project, params],
    queryFn: () => requestsService.list(slug, project, params),
    enabled: Boolean(slug),
    placeholderData: keepPreviousData,
  });
}

/** The mail that waits for a decision in a project (TMS-50). */
export function useWaitingRequests(project: string, limit: number) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...requestsKey(slug), "waiting", project, limit],
    queryFn: () => requestsService.waiting(slug, project, limit),
    enabled: Boolean(slug),
    placeholderData: keepPreviousData,
  });
}

/**
 * The project of a conversation. `state` is anything that also changes the
 * request when it changes in the inbox, such as the status.
 */
export function useConversationRequest(
  uuid: string,
  state: string,
  enabled: boolean,
) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...requestsKey(slug), "conversation", uuid, state],
    queryFn: () => requestsService.get(slug, uuid),
    enabled: Boolean(slug) && enabled,
    placeholderData: (previous, query) =>
      query?.queryKey.includes(uuid) ? previous : undefined,
    retry: false,
  });
}

/**
 * The tasks of a request (TMS-51). Those the user sees are followed live; the
 * others only move the counts, so they are asked for once in a while.
 */
export function useRequestTasks(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: requestTasksKey(slug, uuid),
    queryFn: () => requestsService.tasks(slug, uuid),
    enabled: Boolean(slug),
    refetchInterval: 60_000,
    retry: false,
  });
}

/** In which project the tasks from requests of a project are opened. */
export function useRequestTargets(project: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...requestsKey(slug), "targets", project],
    queryFn: () => requestsService.targets(slug, project),
    enabled: Boolean(slug),
  });
}

/** Every call costs AI credits, so it only runs when somebody asks. */
export function useSuggestRequestLabels(uuid: string) {
  const slug = useSlug();
  return useMutation({
    mutationFn: () => requestsService.suggest(slug, uuid),
  });
}

function useRequestMutation<V, R>(
  run: (slug: string, variables: V) => Promise<R>,
  toastKey?: string | ((variables: V) => string),
) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (variables: V) => run(slug, variables),
    onSuccess: (_, variables) => {
      if (toastKey)
        appToast.success(
          t(typeof toastKey === "function" ? toastKey(variables) : toastKey),
        );
    },
    onError: (error) => {
      const key = isApiError(error) ? requestErrorKey(error) : null;
      appToast.error(
        key
          ? t(key)
          : error instanceof Error
            ? error.message
            : t("common.error_generic"),
      );
    },
    // Also after an error: somebody else may have changed it. The status of a
    // request changes the conversation too.
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: requestsKey(slug) });
      void queryClient.invalidateQueries({ queryKey: ["inbox", slug] });
      void queryClient.invalidateQueries({ queryKey: tasksKeys.all(slug) });
    },
  });
}

export const useCreateRequest = (project: string) =>
  useRequestMutation((slug, body: WorkRequestInput) =>
    requestsService.create(slug, project, body),
  );

export const useLinkRequest = (uuid: string) =>
  useRequestMutation(
    (slug, project: string) => requestsService.link(slug, uuid, project),
    "work.requests.toast.linked",
  );

export const useApproveRequest = (uuid: string) =>
  useRequestMutation(
    (slug, project: string) => requestsService.link(slug, uuid, project),
    "work.requests.waiting.approved",
  );

export const useRejectRequest = (uuid: string) =>
  useRequestMutation(
    (slug, _: void) => requestsService.reject(slug, uuid),
    "work.requests.waiting.rejected",
  );

export const useUpdateRequest = (uuid: string) =>
  useRequestMutation((slug, body: WorkRequestPatch) =>
    requestsService.update(slug, uuid, body),
  );

export const useAddRequestTask = (uuid: string) =>
  useRequestMutation(
    (slug, task: string) => requestsService.addTask(slug, uuid, task),
    "work.request_tasks.linked",
  );

export const useRemoveRequestTask = (uuid: string) =>
  useRequestMutation(
    (slug, task: string) => requestsService.removeTask(slug, uuid, task),
    "work.request_tasks.unlinked",
  );

export const useSetRequestTarget = (project: string) =>
  useRequestMutation(
    (slug, body: WorkRequestRuleInput) =>
      requestsService.setTarget(slug, project, body),
    ({ project_uuid }) =>
      project_uuid
        ? "work.request_targets.saved"
        : "work.request_targets.removed",
  );

export const useUnlinkRequest = (uuid: string) =>
  useRequestMutation(
    (slug, _: void) => requestsService.unlink(slug, uuid),
    "work.requests.toast.unlinked",
  );
