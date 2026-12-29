"use client";

import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useCallback } from "react";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { personName } from "@/features/teams/types";
import { projectsKeys } from "@/features/work/hooks/use-projects";
import { useSearchPeople } from "@/features/work/hooks/use-search-people";
import { taskErrorKey } from "@/features/work/lib/task-errors";
import { requestsService } from "@/features/work/services/requests.service";
import { projectsService } from "@/features/work/services/projects.service";
import { tasksService } from "@/features/work/services/tasks.service";
import type {
  WorkTaskDetail,
  WorkTaskInput,
  WorkTaskPatch,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";
import { appToast } from "@/providers/toast-provider";

const PAGE_SIZE = 20;

/** Query keys carry the organization slug. */
export const tasksKeys = {
  all: (slug: string) => ["tenant", slug, "work", "tasks"] as const,
  detail: (slug: string, uuid: string) =>
    [...tasksKeys.all(slug), "detail", uuid] as const,
  part: (slug: string, uuid: string, part: string) =>
    [...tasksKeys.all(slug), part, uuid] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

/** Asking again does not help when access is denied. */
function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
    return false;
  }
  return failureCount < 1;
}

/**
 * Opens a task, with `request` for a request (TMS-51). Errors are left to the
 * form, which shows them by field.
 */
export function useCreateTask(project: string, request?: string) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkTaskInput) =>
      request
        ? requestsService.openTask(slug, request, project, body)
        : tasksService.create(slug, project, body),
    onSuccess: (task) => {
      if (request) {
        void queryClient.invalidateQueries({
          queryKey: ["tenant", slug, "work", "requests"],
        });
      }
      appToast.success(t("work.tasks.toast.created", { code: task.code }));
      void queryClient.invalidateQueries({ queryKey: tasksKeys.all(slug) });
      // The first task fixes the key of the project.
      void queryClient.invalidateQueries({
        queryKey: projectsKeys.detail(slug, project),
      });
    },
  });
}

export function useTask(uuid: string) {
  const slug = useSlug();
  const { can } = usePermission();
  return useQuery({
    queryKey: tasksKeys.detail(slug, uuid),
    queryFn: () => tasksService.get(slug, uuid),
    enabled: Boolean(slug && uuid) && can(permissions.tenant.work.access),
    retry,
  });
}

/** Tasks behind the codes of a text (TMS-36). */
export function useTaskRefs(codes: string[]) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...tasksKeys.all(slug), "refs", codes.join()],
    queryFn: () => tasksService.refs(slug, codes),
    enabled: Boolean(slug && codes.length),
    retry,
  });
}

/** Tasks opened from chat messages (TMS-43). */
export function useMessageTasks(messages: string[]) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...tasksKeys.all(slug), "messages", messages.join()],
    queryFn: () => tasksService.messageTasks(slug, messages),
    enabled: Boolean(slug && messages.length),
    retry,
  });
}

/** Customer requests behind a task (TMS-51), for who has an inbox. */
export function useTaskRequests(uuid: string) {
  const slug = useSlug();
  const { can } = usePermission();
  return useQuery({
    queryKey: [...tasksKeys.all(slug), "requests", uuid],
    queryFn: () => tasksService.requests(slug, uuid),
    enabled:
      Boolean(slug && uuid) && can(permissions.tenant.conversations.read),
    retry,
  });
}

/** Branches, commits and pull requests of a task (TMS-55). */
export function useTaskGitLinks(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...tasksKeys.all(slug), "git-links", uuid],
    queryFn: () => tasksService.gitLinks(slug, uuid),
    enabled: Boolean(slug && uuid),
    retry,
  });
}

type Paged<T> = { items: T[]; total: number };

/**
 * A list that grows with "load more". With `keep` the old items stay until
 * those of a changed key are there.
 */
export function useTaskPages<T>(
  key: (slug: string) => readonly unknown[],
  load: (
    slug: string,
    page: { limit: number; offset: number },
  ) => Promise<Paged<T>>,
  { keep }: { keep?: boolean } = {},
) {
  const slug = useSlug();
  const query = useInfiniteQuery({
    queryKey: key(slug),
    queryFn: ({ pageParam }) =>
      load(slug, { limit: PAGE_SIZE, offset: pageParam }),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => {
      const loaded = pages.reduce((sum, page) => sum + page.items.length, 0);
      return last.items.length && loaded < last.total ? loaded : undefined;
    },
    placeholderData: keep ? keepPreviousData : undefined,
    enabled: Boolean(slug),
    retry,
  });
  return {
    query,
    items: query.data?.pages.flatMap((page) => page.items) ?? [],
    total: query.data?.pages.at(-1)?.total ?? 0,
  };
}

/** Tasks directly below `parent`. */
export const useSubtasks = (project: string, parent: string) =>
  useTaskPages(
    (slug) => tasksKeys.part(slug, parent, "subtasks"),
    (slug, page) => tasksService.list(slug, project, { ...page, parent }),
  );

export const useTaskComments = (task: string) =>
  useTaskPages(
    (slug) => tasksKeys.part(slug, task, "comments"),
    (slug, page) => tasksService.comments(slug, task, page),
  );

export const useTaskAttachments = (task: string) =>
  useTaskPages(
    (slug) => tasksKeys.part(slug, task, "attachments"),
    (slug, page) => tasksService.attachments(slug, task, page),
  );

export const useTaskActivity = (task: string) =>
  useTaskPages(
    (slug) => tasksKeys.part(slug, task, "activity"),
    (slug, page) => tasksService.activity(slug, task, page),
  );

export function useCommentEdits(task: string, comment: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...tasksKeys.part(slug, task, "comment-edits"), comment],
    queryFn: () => tasksService.commentEdits(slug, task, comment),
    enabled: Boolean(slug),
    retry,
  });
}

/**
 * A change on a task page. Afterwards everything about tasks is read again: a
 * change also moves the activity, and the tasks around this one. `quiet` errors
 * are left to the caller.
 */
export function useTaskMutation<V, R>(
  run: (slug: string, variables: V) => Promise<R>,
  { quiet }: { quiet?: (error: unknown) => boolean } = {},
) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (variables: V) => run(slug, variables),
    onError: (error) => {
      if (quiet?.(error)) return;
      const key = isApiError(error) ? taskErrorKey(error) : null;
      appToast.error(
        key
          ? t(key)
          : error instanceof Error
            ? error.message
            : t("common.error_generic"),
      );
    },
    // Also after an error: the task may have changed meanwhile.
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: tasksKeys.all(slug) }),
  });
}

export const isBlocked = (error: unknown) =>
  isApiError(error) && error.code === "WORK_TASK_BLOCKED";

/** Changes fields of the task. The caller asks about open blockers. */
export function useUpdateTask(task: WorkTaskDetail) {
  const queryClient = useQueryClient();
  return useTaskMutation(
    async (slug, body: Omit<WorkTaskPatch, "version">) => {
      const next = await tasksService.update(slug, task.uuid, {
        ...body,
        version: task.version,
      });
      queryClient.setQueryData(tasksKeys.detail(slug, task.uuid), next);
      return next;
    },
    { quiet: isBlocked },
  );
}

/** Members of a project for a combobox; without one, of the organization. */
export function useProjectPeople(project: string | null) {
  const slug = useSlug();
  const queryClient = useQueryClient();
  const searchAll = useSearchPeople();
  return useCallback(
    async (q: string) => {
      if (!project) return searchAll(q);
      const members = await queryClient.fetchQuery({
        queryKey: projectsKeys.members(slug, project),
        queryFn: () => projectsService.members(slug, project, { silent: true }),
        staleTime: 30_000,
      });
      const needle = q.trim().toLocaleLowerCase("tr");
      return members
        .map((member) => ({
          value: member.uuid,
          label: personName(member),
          description: member.email,
        }))
        .filter((person) =>
          `${person.label} ${person.description}`
            .toLocaleLowerCase("tr")
            .includes(needle),
        );
    },
    [project, queryClient, searchAll, slug],
  );
}

/**
 * People to assign or mention: the members of the project. A department the
 * task is dispatched to looks for its own people, so in the organization.
 */
export function useTaskPeople(task: WorkTaskDetail) {
  // Who may work on the task but not edit it got it through a dispatch.
  const dispatched = task.via_dispatch || (task.can_work && !task.can_edit);
  return useProjectPeople(dispatched ? null : task.project.uuid);
}

/** Adds files to the task and returns them, one by one for the quota. */
export function useAttachFiles(task: string) {
  const { mutateAsync } = useTaskMutation(async (slug, files: File[]) => {
    const added = [];
    for (const file of files) {
      added.push(await tasksService.upload(slug, task, file));
    }
    return added;
  });
  return mutateAsync;
}

/** Tasks of the project for a combobox, without `except`. */
export function useSearchTasks(project: string, except: string[]) {
  const slug = useSlug();
  const hidden = except.join();
  return useCallback(
    async (q: string) => {
      const page = await tasksService.list(slug, project, {
        limit: 20,
        q: q || undefined,
      });
      return page.items
        .filter((task) => !hidden.includes(task.uuid))
        .map((task) => ({
          value: task.uuid,
          label: `${task.code} ${task.title}`,
        }));
    },
    [hidden, project, slug],
  );
}
