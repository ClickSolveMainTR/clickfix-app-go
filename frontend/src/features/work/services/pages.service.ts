import type {
  WorkPage,
  WorkPageInput,
  WorkPageList,
  WorkPagePatch,
  WorkPageScope,
  WorkPageVersionDetail,
  WorkPageVersionPage,
  WorkTaskDraftSession,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };
const at = (slug: string, uuid: string) => ({
  params: { header: header(slug), path: { uuid } },
});

/** One place with pages: one's own notes, or the wiki of `uuid` (TMS-38). */
export type PageSpace = { scope: WorkPageScope; uuid?: string };

const spaceFields = ({ scope, uuid }: PageSpace) => ({
  scope,
  department_uuid: scope === "department" ? uuid : undefined,
  project_uuid: scope === "project" ? uuid : undefined,
});

/** Notes and wiki pages (TMS-38). */
export const pagesService = {
  departments: async (slug: string) => {
    const data = await unwrap<{ items: { uuid: string; name: string }[] }>(
      await apiClient.GET("/v1/work/page-departments", {
        params: { header: header(slug) },
      }),
      silent,
    );
    return data.items;
  },

  list: async (slug: string, space: PageSpace, deleted: boolean) =>
    unwrap<WorkPageList>(
      await apiClient.GET("/v1/work/pages", {
        params: {
          header: header(slug),
          query: { ...spaceFields(space), deleted: deleted || undefined },
        },
      }),
      silent,
    ),

  get: async (slug: string, uuid: string) =>
    unwrap<WorkPage>(
      await apiClient.GET("/v1/work/pages/{uuid}", at(slug, uuid)),
      silent,
    ),

  create: async (
    slug: string,
    space: PageSpace,
    body: Pick<WorkPageInput, "title" | "parent_uuid">,
  ) =>
    unwrap<WorkPage>(
      await apiClient.POST("/v1/work/pages", {
        params: { header: header(slug) },
        body: { ...spaceFields(space), ...body },
      }),
      silent,
    ),

  update: async (slug: string, uuid: string, body: WorkPagePatch) =>
    unwrap<WorkPage>(
      await apiClient.PATCH("/v1/work/pages/{uuid}", {
        ...at(slug, uuid),
        body,
      }),
      silent,
    ),

  remove: async (slug: string, uuid: string) =>
    unwrap<{ deleted: number }>(
      await apiClient.DELETE("/v1/work/pages/{uuid}", at(slug, uuid)),
      silent,
    ),

  restore: async (slug: string, uuid: string) =>
    unwrap<WorkPage>(
      await apiClient.POST("/v1/work/pages/{uuid}/restore", at(slug, uuid)),
      silent,
    ),

  versions: async (
    slug: string,
    uuid: string,
    query: { limit: number; offset: number },
  ) =>
    unwrap<WorkPageVersionPage>(
      await apiClient.GET("/v1/work/pages/{uuid}/versions", {
        params: { header: header(slug), path: { uuid }, query },
      }),
      silent,
    ),

  version: async (slug: string, uuid: string, version: number) =>
    unwrap<WorkPageVersionDetail>(
      await apiClient.GET("/v1/work/pages/{uuid}/versions/{version}", {
        params: { header: header(slug), path: { uuid, version } },
      }),
      silent,
    ),

  /** `seen` is the version the page has now, as far as this one knows. */
  restoreVersion: async (
    slug: string,
    uuid: string,
    version: number,
    seen: number,
  ) =>
    unwrap<WorkPage>(
      await apiClient.POST("/v1/work/pages/{uuid}/versions/{version}/restore", {
        params: { header: header(slug), path: { uuid, version } },
        body: { version: seen },
      }),
      silent,
    ),

  draftSession: async (slug: string, uuid: string) =>
    unwrap<WorkTaskDraftSession>(
      await apiClient.POST(
        "/v1/work/pages/{uuid}/draft-session",
        at(slug, uuid),
      ),
      silent,
    ),
};
