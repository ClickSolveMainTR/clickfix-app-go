import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, orgHeader, unwrap } from '@/core/api/client';
import { orgKey, useOrgSlug } from '@/core/api/org';
import type { components } from '@/core/api/schema';
import { P, useCan } from '@/core/auth/permissions';

import type { AssigneeFilter, CategoryFilter } from './core';

/**
 * Work management on mobile (CF-289, TMS-90): projects, the tasks of a
 * project, my tasks and one task with its comments. The panel keeps the rest
 * (boards, approvals, channels, settings). Same endpoints as the web:
 * `/v1/work/projects`, `/v1/work/projects/{uuid}/tasks`, `/v1/work/my-tasks`,
 * `/v1/work/tasks/{uuid}` and what hangs below.
 */
export type MyTask = components['schemas']['WorkDispatchedTask'];
export type WorkTask = components['schemas']['WorkTaskDetail'];
export type WorkStatus = components['schemas']['WorkConfigItem'];
export type WorkComment = components['schemas']['WorkComment'];
export type WorkActivity = components['schemas']['WorkTaskActivity'];
export type WorkAttachment = components['schemas']['WorkTaskAttachment'];
export type WorkProject = components['schemas']['WorkProject'];
export type WorkProjectDetail = components['schemas']['WorkProjectDetail'];
export type ProjectTask = components['schemas']['WorkTask'];

const PAGE = 30;
export const workKeys = {
  all: (org: string) => orgKey(org, 'work'),
  overview: (org: string) => [...workKeys.all(org), 'overview'] as const,
  projects: (org: string) => [...workKeys.all(org), 'projects'] as const,
  projectList: (org: string, q: string, archived: boolean) =>
    [...workKeys.all(org), 'projects', 'list', q, archived] as const,
  project: (org: string, uuid: string) => [...workKeys.all(org), 'project', uuid] as const,
  projectTasks: (org: string, uuid: string, assignee: AssigneeFilter, q: string) =>
    [...workKeys.all(org), 'project', uuid, 'tasks', assignee, q] as const,
  mine: (org: string, category: CategoryFilter, project: string | null) =>
    [...workKeys.all(org), 'mine', category, project] as const,
  task: (org: string, uuid: string) => [...workKeys.all(org), 'task', uuid] as const,
  config: (org: string, project: string) => [...workKeys.all(org), 'config', project] as const,
};

/**
 * Whether the member may open work management here: `tenant.work.access` and
 * the organization's module on (`GET /v1/work` answers 404 when it is off).
 * The panel's sidebar asks the same (`frontend/src/features/work/nav`).
 */
export function useWorkAvailable() {
  const org = useOrgSlug();
  const can = useCan();
  const allowed = can(P.workAccess);
  const overview = useQuery({
    queryKey: workKeys.overview(org),
    enabled: !!org && allowed,
    staleTime: 5 * 60_000,
    retry: false,
    queryFn: () => unwrap(api.GET('/v1/work', { params: { header: orgHeader() } })),
  });
  return allowed && overview.isSuccess && overview.data.enabled;
}

type MyTaskPage = { items: MyTask[]; total: number; limit: number; offset: number };

export function useMyTasks(category: CategoryFilter, project: string | null) {
  const org = useOrgSlug();
  const can = useCan();
  return useInfiniteQuery({
    queryKey: workKeys.mine(org, category, project),
    enabled: !!org && can(P.workAccess),
    initialPageParam: 0,
    staleTime: 30_000,
    placeholderData: (prev) => prev,
    queryFn: ({ pageParam }): Promise<MyTaskPage> =>
      unwrap(
        api.GET('/v1/work/my-tasks', {
          params: {
            header: orgHeader(),
            query: {
              limit: PAGE,
              offset: pageParam,
              ...(category === 'open' ? {} : { category }),
              ...(project ? { project_uuid: project } : {}),
            },
          },
        }),
      ),
    getNextPageParam: (last: MyTaskPage) =>
      last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined,
  });
}

/** Projects the member sees, for the project filter. */
export function useWorkProjects() {
  const org = useOrgSlug();
  const can = useCan();
  return useQuery({
    queryKey: workKeys.projects(org),
    enabled: !!org && can(P.workAccess),
    staleTime: 5 * 60_000,
    queryFn: () => unwrap(api.GET('/v1/work/projects', { params: { header: orgHeader(), query: { limit: 100 } } })),
  });
}

type ProjectPage = { items: WorkProject[]; total: number; limit: number; offset: number };

/** The projects screen: those the member sees, by name; `q` searches name and key. */
export function useProjectList(q: string, archived: boolean) {
  const org = useOrgSlug();
  const can = useCan();
  return useInfiniteQuery({
    queryKey: workKeys.projectList(org, q, archived),
    enabled: !!org && can(P.workAccess),
    initialPageParam: 0,
    staleTime: 60_000,
    placeholderData: (prev) => prev,
    queryFn: ({ pageParam }): Promise<ProjectPage> =>
      unwrap(
        api.GET('/v1/work/projects', {
          params: {
            header: orgHeader(),
            query: { limit: PAGE, offset: pageParam, ...(q ? { q } : {}), ...(archived ? { archived: true } : {}) },
          },
        }),
      ),
    getNextPageParam: (last: ProjectPage) =>
      last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined,
  });
}

/** One project; `404` when the member may not see it. */
export function useWorkProject(uuid: string) {
  const org = useOrgSlug();
  const can = useCan();
  return useQuery({
    queryKey: workKeys.project(org, uuid),
    enabled: !!org && !!uuid && can(P.workAccess),
    staleTime: 60_000,
    queryFn: () => unwrap(api.GET('/v1/work/projects/{uuid}', { params: { header: orgHeader(), path: { uuid } } })),
  });
}

type ProjectTaskPage = { items: ProjectTask[]; total: number; limit: number; offset: number };

/** The tasks of a project, subtasks included, by status category (open ones first). */
export function useProjectTasks(uuid: string, assignee: AssigneeFilter, q: string) {
  const org = useOrgSlug();
  const can = useCan();
  return useInfiniteQuery({
    queryKey: workKeys.projectTasks(org, uuid, assignee, q),
    enabled: !!org && !!uuid && can(P.workAccess),
    initialPageParam: 0,
    staleTime: 30_000,
    placeholderData: (prev) => prev,
    queryFn: ({ pageParam }): Promise<ProjectTaskPage> =>
      unwrap(
        api.GET('/v1/work/projects/{uuid}/tasks', {
          params: {
            header: orgHeader(),
            path: { uuid },
            query: {
              limit: PAGE,
              offset: pageParam,
              sort: 'status',
              ...(assignee === 'all' ? {} : { assignee }),
              ...(q ? { q } : {}),
            },
          },
        }),
      ),
    getNextPageParam: (last: ProjectTaskPage) =>
      last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined,
  });
}

export function useWorkTask(uuid: string) {
  const org = useOrgSlug();
  const can = useCan();
  return useQuery({
    queryKey: workKeys.task(org, uuid),
    enabled: !!org && !!uuid && can(P.workAccess),
    staleTime: 15_000,
    queryFn: () => unwrap(api.GET('/v1/work/tasks/{uuid}', { params: { header: orgHeader(), path: { uuid } } })),
  });
}

/**
 * The statuses to choose from: a department the task is dispatched to gets
 * them with the task, everybody else reads the project's configuration.
 */
export function useTaskStatuses(task: WorkTask | undefined) {
  const org = useOrgSlug();
  const project = task && !task.via_dispatch ? task.project.uuid : '';
  const config = useQuery({
    queryKey: workKeys.config(org, project),
    enabled: !!org && !!project,
    staleTime: 5 * 60_000,
    queryFn: () =>
      unwrap(api.GET('/v1/work/projects/{uuid}/config', { params: { header: orgHeader(), path: { uuid: project } } })),
  });
  if (!task) return [];
  return task.via_dispatch ? task.statuses : (config.data?.statuses.items ?? []);
}

export function useSetTaskStatus(uuid: string) {
  const org = useOrgSlug();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { version: number; status: string; ignoreBlockers?: boolean }) =>
      unwrap(
        api.PATCH('/v1/work/tasks/{uuid}', {
          params: { header: orgHeader(), path: { uuid } },
          body: {
            version: v.version,
            status_uuid: v.status,
            ...(v.ignoreBlockers ? { ignore_blockers: true } : {}),
          },
        }),
      ),
    onSuccess: (task) => qc.setQueryData(workKeys.task(org, uuid), task),
    onSettled: () => void qc.invalidateQueries({ queryKey: workKeys.all(org) }),
  });
}

const commentsKey = (org: string, uuid: string) => [...workKeys.task(org, uuid), 'comments'] as const;
const activityKey = (org: string, uuid: string) => [...workKeys.task(org, uuid), 'activity'] as const;
const attachmentsKey = (org: string, uuid: string) => [...workKeys.task(org, uuid), 'attachments'] as const;

/** Newest first; the latest 50. */
export function useTaskComments(uuid: string) {
  const org = useOrgSlug();
  return useQuery({
    queryKey: commentsKey(org, uuid),
    enabled: !!org && !!uuid,
    staleTime: 15_000,
    queryFn: () =>
      unwrap(
        api.GET('/v1/work/tasks/{uuid}/comments', {
          params: { header: orgHeader(), path: { uuid }, query: { limit: 50 } },
        }),
      ),
  });
}

export function useAddTaskComment(uuid: string) {
  const org = useOrgSlug();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: string) =>
      unwrap(
        api.POST('/v1/work/tasks/{uuid}/comments', {
          params: { header: orgHeader(), path: { uuid } },
          body: { body },
        }),
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: commentsKey(org, uuid) });
      void qc.invalidateQueries({ queryKey: activityKey(org, uuid) });
    },
  });
}

/** Newest first; the latest 50. */
export function useTaskActivity(uuid: string) {
  const org = useOrgSlug();
  return useQuery({
    queryKey: activityKey(org, uuid),
    enabled: !!org && !!uuid,
    staleTime: 15_000,
    queryFn: () =>
      unwrap(
        api.GET('/v1/work/tasks/{uuid}/activity', {
          params: { header: orgHeader(), path: { uuid }, query: { limit: 50 } },
        }),
      ),
  });
}

export function useTaskAttachments(uuid: string) {
  const org = useOrgSlug();
  return useQuery({
    queryKey: attachmentsKey(org, uuid),
    enabled: !!org && !!uuid,
    staleTime: 30_000,
    queryFn: () =>
      unwrap(
        api.GET('/v1/work/tasks/{uuid}/attachments', {
          params: { header: orgHeader(), path: { uuid }, query: { limit: 100 } },
        }),
      ),
  });
}

/** A short-lived link to a file of the task; the API owns the URL (never a storage key). */
export function taskAttachmentUrl(task: string, attachment: string) {
  return unwrap(
    api.POST('/v1/work/tasks/{uuid}/attachments/{attachment_uuid}/signed-url', {
      params: { header: orgHeader(), path: { uuid: task, attachment_uuid: attachment } },
      body: { variant: 'original' },
    }),
  );
}
