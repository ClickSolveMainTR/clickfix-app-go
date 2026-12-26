"use client";

import {
  keepPreviousData,
  useIsFetching,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  isBlocked,
  tasksKeys,
  useTaskMutation,
  useTaskPages,
} from "@/features/work/hooks/use-tasks";
import { toListQuery } from "@/features/work/lib/task-view";
import { tasksService } from "@/features/work/services/tasks.service";
import type {
  WorkConfigItem,
  WorkTask,
  WorkTaskBulkInput,
  WorkTaskViewCreate,
  WorkTaskViewFilters,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const viewsKey = (slug: string, project: string) =>
  ["tenant", slug, "work", "task-views", project] as const;

/** The list and the board of a project; a live update reads both by this key. */
const listKey = (slug: string, project: string) =>
  [...tasksKeys.all(slug), "list", project] as const;

/** A page of the tasks of a project (TMS-26); every task change reloads it. */
export function useTasksList(
  project: string,
  filters: WorkTaskViewFilters,
  page: { limit: number; offset: number },
  { enabled = true }: { enabled?: boolean } = {},
) {
  const slug = useActiveOrganization().active?.slug ?? "";
  return useQuery({
    queryKey: [...listKey(slug, project), filters, page],
    queryFn: () =>
      tasksService.list(slug, project, { ...toListQuery(filters), ...page }),
    enabled: Boolean(slug) && enabled,
    placeholderData: keepPreviousData,
  });
}

/** Reads what is on screen again, the list or the board. */
export function useRefreshTasks(project: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  const queryClient = useQueryClient();
  const queryKey = listKey(slug, project);
  return {
    refresh: () => void queryClient.invalidateQueries({ queryKey }),
    isFetching: useIsFetching({ queryKey }) > 0,
  };
}

/** The cards of one column of the board (TMS-27). */
export const useBoardColumn = (
  project: string,
  status: string,
  filters: WorkTaskViewFilters,
) =>
  useTaskPages(
    (slug) => [...listKey(slug, project), "board", status, filters],
    (slug, page) =>
      tasksService.list(slug, project, {
        ...toListQuery(filters),
        ...page,
        status,
      }),
    { keep: true },
  );

type TaskMove = {
  task: WorkTask;
  to: WorkConfigItem;
  ignoreBlockers?: boolean;
};

/**
 * Gives a card another status. It ends when the columns show it, but
 * `onRefused` runs at once: the card goes back, or the caller asks about open
 * blockers. Other errors are shown here.
 */
export function useMoveTask(
  project: string,
  onRefused: (move: TaskMove, error: unknown) => void,
) {
  const slug = useActiveOrganization().active?.slug ?? "";
  const queryClient = useQueryClient();
  const { mutateAsync } = useTaskMutation(
    async (org, move: TaskMove) => {
      try {
        return await tasksService.update(org, move.task.uuid, {
          version: move.task.version,
          status_uuid: move.to.uuid,
          ignore_blockers: move.ignoreBlockers || undefined,
        });
      } catch (error) {
        onRefused(move, error);
        throw error;
      }
    },
    { quiet: isBlocked },
  );
  return async (move: TaskMove) => {
    await mutateAsync(move);
    // The live message of this change starts the reading again, and waiting for
    // the first one ends early, with the old columns still on screen.
    const reading = {
      queryKey: listKey(slug, project),
      type: "active",
      fetchStatus: "fetching",
    } as const;
    while (queryClient.isFetching(reading)) {
      await queryClient.refetchQueries(reading, { cancelRefetch: false });
    }
  };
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
