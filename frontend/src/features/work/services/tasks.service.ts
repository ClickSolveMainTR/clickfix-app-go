import { apiConfig } from "@/config/api";
import type {
  WorkComment,
  WorkCommentEdit,
  WorkCommentInput,
  WorkCommentPage,
  WorkTaskActivityPage,
  WorkTaskAttachment,
  WorkTaskAttachmentPage,
  WorkTaskBulkInput,
  WorkTaskBulkResult,
  WorkTaskDependencyType,
  WorkTaskDetail,
  WorkTaskDraftSession,
  WorkTaskInput,
  WorkTaskPage,
  WorkTaskPatch,
  WorkTaskRequests,
  WorkMessageTask,
  WorkTaskGitLink,
  WorkTaskRef,
  WorkTaskView,
  WorkTaskViewCreate,
  WorkTaskViewPatch,
} from "@/features/work/types";
import type { operations } from "@/generated/api";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };
const at = <P extends object>(slug: string, path: P) => ({
  params: { header: header(slug), path },
});

type Page = { limit: number; offset: number };

/** Tasks of a project (TMS-22) and everything on one task (TMS-29). */
export const tasksService = {
  list: async (
    slug: string,
    project: string,
    query: NonNullable<operations["listWorkTasks"]["parameters"]["query"]>,
  ) => {
    const result = await apiClient.GET("/v1/work/projects/{uuid}/tasks", {
      params: { header: header(slug), path: { uuid: project }, query },
    });
    return unwrap<WorkTaskPage>(result, silent);
  },

  create: async (slug: string, project: string, body: WorkTaskInput) => {
    const result = await apiClient.POST("/v1/work/projects/{uuid}/tasks", {
      params: { header: header(slug), path: { uuid: project } },
      body,
    });
    return unwrap<WorkTaskDetail>(result, silent);
  },

  bulk: async (slug: string, project: string, body: WorkTaskBulkInput) =>
    unwrap<WorkTaskBulkResult>(
      await apiClient.POST("/v1/work/projects/{uuid}/tasks/bulk", {
        ...at(slug, { uuid: project }),
        body,
      }),
      silent,
    ),

  views: async (slug: string, project: string) => {
    const data = await unwrap<{ items: WorkTaskView[] }>(
      await apiClient.GET(
        "/v1/work/projects/{uuid}/task-views",
        at(slug, { uuid: project }),
      ),
      silent,
    );
    return data.items;
  },

  createView: async (slug: string, project: string, body: WorkTaskViewCreate) =>
    unwrap<WorkTaskView>(
      await apiClient.POST("/v1/work/projects/{uuid}/task-views", {
        ...at(slug, { uuid: project }),
        body,
      }),
      silent,
    ),

  updateView: async (
    slug: string,
    project: string,
    view: string,
    body: WorkTaskViewPatch,
  ) =>
    unwrap<WorkTaskView>(
      await apiClient.PATCH("/v1/work/projects/{uuid}/task-views/{view_uuid}", {
        ...at(slug, { uuid: project, view_uuid: view }),
        body,
      }),
      silent,
    ),

  removeView: async (slug: string, project: string, view: string) =>
    unwrap<unknown>(
      await apiClient.DELETE(
        "/v1/work/projects/{uuid}/task-views/{view_uuid}",
        at(slug, { uuid: project, view_uuid: view }),
      ),
      silent,
    ),

  /** The tasks behind the codes, without those the caller does not see. */
  refs: async (slug: string, codes: string[]) => {
    const data = await unwrap<{ items: WorkTaskRef[] }>(
      await apiClient.GET("/v1/work/task-refs", {
        params: { header: header(slug), query: { codes: codes.join() } },
      }),
      silent,
    );
    return data.items;
  },

  /** The customer requests behind a task (TMS-51). */
  requests: async (slug: string, uuid: string) =>
    unwrap<WorkTaskRequests>(
      await apiClient.GET("/v1/work/tasks/{uuid}/requests", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  messageTasks: async (slug: string, messages: string[]) => {
    const data = await unwrap<{ items: WorkMessageTask[] }>(
      await apiClient.GET("/v1/work/message-tasks", {
        params: {
          header: header(slug),
          query: { messages: messages.join() },
        },
      }),
      silent,
    );
    return data.items;
  },

  gitLinks: async (slug: string, uuid: string) => {
    const data = await unwrap<{ items: WorkTaskGitLink[] }>(
      await apiClient.GET(
        "/v1/work/tasks/{uuid}/git-links",
        at(slug, { uuid }),
      ),
      silent,
    );
    return data.items;
  },

  get: async (slug: string, uuid: string) =>
    unwrap<WorkTaskDetail>(
      await apiClient.GET("/v1/work/tasks/{uuid}", at(slug, { uuid })),
      silent,
    ),

  update: async (slug: string, uuid: string, body: WorkTaskPatch) =>
    unwrap<WorkTaskDetail>(
      await apiClient.PATCH("/v1/work/tasks/{uuid}", {
        ...at(slug, { uuid }),
        body,
      }),
      silent,
    ),

  remove: async (slug: string, uuid: string) =>
    unwrap<unknown>(
      await apiClient.DELETE("/v1/work/tasks/{uuid}", at(slug, { uuid })),
      silent,
    ),

  addDependency: async (
    slug: string,
    uuid: string,
    other: string,
    type: WorkTaskDependencyType,
  ) =>
    unwrap<WorkTaskDetail>(
      await apiClient.PUT("/v1/work/tasks/{uuid}/dependencies/{task_uuid}", {
        ...at(slug, { uuid, task_uuid: other }),
        body: { type },
      }),
      silent,
    ),

  removeDependency: async (slug: string, uuid: string, other: string) =>
    unwrap<WorkTaskDetail>(
      await apiClient.DELETE(
        "/v1/work/tasks/{uuid}/dependencies/{task_uuid}",
        at(slug, { uuid, task_uuid: other }),
      ),
      silent,
    ),

  dispatch: async (slug: string, uuid: string, department: string) =>
    unwrap<WorkTaskDetail>(
      await apiClient.PUT(
        "/v1/work/tasks/{uuid}/dispatches/{department_uuid}",
        at(slug, { uuid, department_uuid: department }),
      ),
      silent,
    ),

  withdraw: async (slug: string, uuid: string, department: string) =>
    unwrap<WorkTaskDetail>(
      await apiClient.DELETE(
        "/v1/work/tasks/{uuid}/dispatches/{department_uuid}",
        at(slug, { uuid, department_uuid: department }),
      ),
      silent,
    ),

  activity: async (slug: string, uuid: string, query: Page) =>
    unwrap<WorkTaskActivityPage>(
      await apiClient.GET("/v1/work/tasks/{uuid}/activity", {
        params: { header: header(slug), path: { uuid }, query },
      }),
      silent,
    ),

  comments: async (slug: string, uuid: string, query: Page) =>
    unwrap<WorkCommentPage>(
      await apiClient.GET("/v1/work/tasks/{uuid}/comments", {
        params: { header: header(slug), path: { uuid }, query },
      }),
      silent,
    ),

  addComment: async (slug: string, uuid: string, body: WorkCommentInput) =>
    unwrap<WorkComment>(
      await apiClient.POST("/v1/work/tasks/{uuid}/comments", {
        ...at(slug, { uuid }),
        body,
      }),
      silent,
    ),

  editComment: async (
    slug: string,
    uuid: string,
    comment: string,
    body: WorkCommentInput,
  ) =>
    unwrap<WorkComment>(
      await apiClient.PATCH("/v1/work/tasks/{uuid}/comments/{comment_uuid}", {
        ...at(slug, { uuid, comment_uuid: comment }),
        body,
      }),
      silent,
    ),

  removeComment: async (slug: string, uuid: string, comment: string) =>
    unwrap<unknown>(
      await apiClient.DELETE(
        "/v1/work/tasks/{uuid}/comments/{comment_uuid}",
        at(slug, { uuid, comment_uuid: comment }),
      ),
      silent,
    ),

  draftSession: async (slug: string, uuid: string) =>
    unwrap<WorkTaskDraftSession>(
      await apiClient.POST(
        "/v1/work/tasks/{uuid}/draft-session",
        at(slug, { uuid }),
      ),
      silent,
    ),

  commentEdits: async (slug: string, uuid: string, comment: string) => {
    const data = await unwrap<{ items: WorkCommentEdit[] }>(
      await apiClient.GET(
        "/v1/work/tasks/{uuid}/comments/{comment_uuid}/edits",
        at(slug, { uuid, comment_uuid: comment }),
      ),
      silent,
    );
    return data.items;
  },

  attachments: async (slug: string, uuid: string, query: Page) =>
    unwrap<WorkTaskAttachmentPage>(
      await apiClient.GET("/v1/work/tasks/{uuid}/attachments", {
        params: { header: header(slug), path: { uuid }, query },
      }),
      silent,
    ),

  upload: async (slug: string, uuid: string, file: File) => {
    const form = new FormData();
    form.append("file", file);
    return unwrap<WorkTaskAttachment>(
      await apiClient.POST("/v1/work/tasks/{uuid}/attachments", {
        ...at(slug, { uuid }),
        body: form as never,
        bodySerializer: (body: unknown) => body as FormData,
      }),
      silent,
    );
  },

  /** Opens a file through its short-lived link. */
  openAttachment: async (slug: string, uuid: string, attachment: string) => {
    // The tab opens inside the click: after an await it counts as a popup.
    const tab = window.open("about:blank", "_blank");
    if (tab) tab.opener = null;
    try {
      const link = await unwrap<{ url: string }>(
        await apiClient.POST(
          "/v1/work/tasks/{uuid}/attachments/{attachment_uuid}/signed-url",
          { ...at(slug, { uuid, attachment_uuid: attachment }), body: {} },
        ),
        silent,
      );
      const url = `${apiConfig.baseUrl}${link.url}`;
      if (tab) tab.location.href = url;
      else window.open(url, "_blank", "noopener");
    } catch (error) {
      tab?.close();
      throw error;
    }
  },

  removeAttachment: async (slug: string, uuid: string, attachment: string) =>
    unwrap<unknown>(
      await apiClient.DELETE(
        "/v1/work/tasks/{uuid}/attachments/{attachment_uuid}",
        at(slug, { uuid, attachment_uuid: attachment }),
      ),
      silent,
    ),
};
