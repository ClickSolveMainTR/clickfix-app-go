import type {
  WorkNightAgentRun,
  WorkNightAgentSettings,
  WorkNightAgentSettingsInput,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
/** Errors are shown by the card. */
const silent = { silent: true };

/** The night agent of a project (CF-295). */
export const nightAgentService = {
  settings: async (slug: string, project: string) =>
    unwrap<WorkNightAgentSettings>(
      await apiClient.GET("/v1/work/projects/{uuid}/night-agent", {
        params: { header: header(slug), path: { uuid: project } },
      }),
      silent,
    ),

  saveSettings: async (
    slug: string,
    project: string,
    body: WorkNightAgentSettingsInput,
  ) =>
    unwrap<WorkNightAgentSettings>(
      await apiClient.PUT("/v1/work/projects/{uuid}/night-agent", {
        params: { header: header(slug), path: { uuid: project } },
        body,
      }),
      silent,
    ),

  runs: async (slug: string, project: string) =>
    unwrap<WorkNightAgentRun[]>(
      await apiClient.GET("/v1/work/projects/{uuid}/night-agent/runs", {
        params: { header: header(slug), path: { uuid: project } },
      }),
      silent,
    ),
};
