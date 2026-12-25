"use client";

import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { tasksKeys, useTaskMutation } from "@/features/work/hooks/use-tasks";
import { toListQuery } from "@/features/work/lib/task-view";
import { tasksService } from "@/features/work/services/tasks.service";
import type {
  WorkTaskBulkInput,
  WorkTaskViewCreate,
  WorkTaskViewFilters,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const viewsKey = (slug: string, project: string) =>
  ["tenant", slug, "work", "task-views", project] as const;

/** A page of the tasks of a project (TMS-26); every task change reloads it. */
export function useTasksList(
  project: string,
  filters: WorkTaskViewFilters,
  page: { limit: number; offset: number },
) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: [...tasksKeys.all(slug), "list", project, filters, page],
    queryFn: () =>
      tasksService.list(slug, project, { ...toListQuery(filters), ...page }),
    enabled: Boolean(slug),
    placeholderData: keepPreviousData,
  });
}

export const useBulkTasks = (project: string) =>
  useTaskMutation((slug, body: WorkTaskBulkInput) =>
    tasksService.bulk(slug, project, body),
  );

export function useTaskViews(project: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: viewsKey(slug, project),
    queryFn: () => tasksService.views(slug, project),
    enabled: Boolean(slug),
  });
}

function useViewMutation<V, R>(
  project: string,
  run: (slug: string, variables: V) => Promise<R>,
  toastKey: string,
) {
  const slug = useActiveOrganization().active?.slug ?? "";
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (variables: V) => run(slug, variables),
    onError: (error) =>
      appToast.error(
        isApiError(error) && error.isNotFound
          ? t("work.tasks.views.not_found")
          : error instanceof Error
            ? error.message
            : t("common.error_generic"),
      ),
    onSuccess: () => appToast.success(t(toastKey)),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: viewsKey(slug, project) }),
  });
}

export function useTaskViewMutations(project: string) {
  return {
    create: useViewMutation(
      project,
      (slug, body: WorkTaskViewCreate) =>
        tasksService.createView(slug, project, body),
      "work.tasks.views.saved",
    ),
    update: useViewMutation(
      project,
      (slug, view: { uuid: string; filters: WorkTaskViewFilters }) =>
        tasksService.updateView(slug, project, view.uuid, {
          filters: view.filters,
        }),
      "work.tasks.views.saved",
    ),
    remove: useViewMutation(
      project,
      (slug, uuid: string) => tasksService.removeView(slug, project, uuid),
      "work.tasks.views.deleted",
    ),
  };
}
