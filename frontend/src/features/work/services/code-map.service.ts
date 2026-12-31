import type {
  WorkCodeExtraction,
  WorkCodeMap,
  WorkCodeModule,
  WorkCodeModuleInput,
  WorkCodeModuleOf,
  WorkCodeRepository,
  WorkCodeRepositoryInput,
  WorkCodeSettings,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
/** Errors are shown by the card, and `WORK_CODE_MAP_DISABLED` never. */
const silent = { silent: true };

/** The code map of projects (CF-292). */
export const codeMapService = {
  settings: async (slug: string) =>
    unwrap<WorkCodeSettings>(
      await apiClient.GET("/v1/work/code/settings", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  saveSettings: async (slug: string, enabled: boolean) =>
    unwrap<WorkCodeSettings>(
      await apiClient.PUT("/v1/work/code/settings", {
        params: { header: header(slug) },
        body: { enabled },
      }),
      silent,
    ),

  map: async (slug: string, uuid: string) =>
    unwrap<WorkCodeMap>(
      await apiClient.GET("/v1/work/projects/{uuid}/code-map", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  linkRepository: async (
    slug: string,
    uuid: string,
    body: WorkCodeRepositoryInput,
  ) =>
    unwrap<WorkCodeRepository>(
      await apiClient.PUT("/v1/work/projects/{uuid}/code-map/repository", {
        params: { header: header(slug), path: { uuid } },
        body,
      }),
      silent,
    ),

  unlinkRepository: async (slug: string, uuid: string) =>
    unwrap(
      await apiClient.DELETE("/v1/work/projects/{uuid}/code-map/repository", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  extract: async (slug: string, uuid: string) =>
    unwrap<WorkCodeExtraction>(
      await apiClient.POST("/v1/work/projects/{uuid}/code-map/extract", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  createModule: async (slug: string, uuid: string, body: WorkCodeModuleInput) =>
    unwrap<WorkCodeModule>(
      await apiClient.POST("/v1/work/projects/{uuid}/code-modules", {
        params: { header: header(slug), path: { uuid } },
        body,
      }),
      silent,
    ),

  updateModule: async (slug: string, uuid: string, body: WorkCodeModuleInput) =>
    unwrap<WorkCodeModule>(
      await apiClient.PATCH("/v1/work/code-modules/{uuid}", {
        params: { header: header(slug), path: { uuid } },
        body,
      }),
      silent,
    ),

  deleteModule: async (slug: string, uuid: string) =>
    unwrap(
      await apiClient.DELETE("/v1/work/code-modules/{uuid}", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  taskModule: async (slug: string, uuid: string) =>
    unwrap<WorkCodeModuleOf>(
      await apiClient.GET("/v1/work/tasks/{uuid}/code-module", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  setTaskModule: async (slug: string, uuid: string, module: string | null) =>
    unwrap<WorkCodeModuleOf>(
      await apiClient.PUT("/v1/work/tasks/{uuid}/code-module", {
        params: { header: header(slug), path: { uuid } },
        body: { module_uuid: module },
      }),
      silent,
    ),

  /** `uuid` is the conversation. */
  requestModule: async (slug: string, uuid: string) =>
    unwrap<WorkCodeModuleOf>(
      await apiClient.GET("/v1/work/requests/{uuid}/code-module", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  setRequestModule: async (slug: string, uuid: string, module: string | null) =>
    unwrap<WorkCodeModuleOf>(
      await apiClient.PUT("/v1/work/requests/{uuid}/code-module", {
        params: { header: header(slug), path: { uuid } },
        body: { module_uuid: module },
      }),
      silent,
    ),
};
