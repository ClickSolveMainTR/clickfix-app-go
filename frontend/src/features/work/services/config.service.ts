import type {
  WorkConfig,
  WorkConfigKind,
  WorkConfigReplacement,
  WorkConfigScope,
  WorkConfigSetInput,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** Statuses, labels and priorities of a project, department or organization (TMS-21). */
export const configService = {
  get: async (slug: string, { type, uuid }: WorkConfigScope) => {
    const result =
      type === "project"
        ? await apiClient.GET("/v1/work/projects/{uuid}/config", {
            params: { header: header(slug), path: { uuid } },
          })
        : await apiClient.GET("/v1/work/scopes/{scope}/{uuid}/config", {
            params: { header: header(slug), path: { scope: type, uuid } },
          });
    return unwrap<WorkConfig>(result, silent);
  },

  save: async (
    slug: string,
    { type, uuid }: WorkConfigScope,
    kind: WorkConfigKind,
    body: WorkConfigSetInput,
  ) => {
    const result =
      type === "project"
        ? await apiClient.PUT("/v1/work/projects/{uuid}/config/{kind}", {
            params: { header: header(slug), path: { uuid, kind } },
            body,
          })
        : await apiClient.PUT("/v1/work/scopes/{scope}/{uuid}/config/{kind}", {
            params: { header: header(slug), path: { scope: type, uuid, kind } },
            body,
          });
    return unwrap<WorkConfig>(result, silent);
  },

  reset: async (
    slug: string,
    { type, uuid }: WorkConfigScope,
    kind: WorkConfigKind,
    replacements: WorkConfigReplacement[],
  ) => {
    const result =
      type === "project"
        ? await apiClient.DELETE("/v1/work/projects/{uuid}/config/{kind}", {
            params: { header: header(slug), path: { uuid, kind } },
            body: { replacements },
          })
        : await apiClient.DELETE(
            "/v1/work/scopes/{scope}/{uuid}/config/{kind}",
            {
              params: {
                header: header(slug),
                path: { scope: type, uuid, kind },
              },
              body: { replacements },
            },
          );
    return unwrap<WorkConfig>(result, silent);
  },
};
