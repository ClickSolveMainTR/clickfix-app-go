import type {
  WorkAutomation,
  WorkAutomationInput,
  WorkAutomationRun,
  WorkAutomationScope,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };
const inScope = (slug: string, { type, uuid }: WorkAutomationScope) => ({
  params: { header: header(slug), path: { scope: type, uuid } },
});
const at = (slug: string, uuid: string) => ({
  params: { header: header(slug), path: { uuid } },
});

/** Automation rules of a project or department (TMS-28). */
export const automationsService = {
  list: async (slug: string, scope: WorkAutomationScope) =>
    unwrap<WorkAutomation[]>(
      await apiClient.GET(
        "/v1/work/scopes/{scope}/{uuid}/automations",
        inScope(slug, scope),
      ),
      silent,
    ),

  create: async (
    slug: string,
    scope: WorkAutomationScope,
    body: WorkAutomationInput,
  ) =>
    unwrap<WorkAutomation>(
      await apiClient.POST("/v1/work/scopes/{scope}/{uuid}/automations", {
        ...inScope(slug, scope),
        body,
      }),
      silent,
    ),

  update: async (slug: string, uuid: string, body: WorkAutomationInput) =>
    unwrap<WorkAutomation>(
      await apiClient.PUT("/v1/work/automations/{uuid}", {
        ...at(slug, uuid),
        body,
      }),
      silent,
    ),

  toggle: async (slug: string, uuid: string, enabled: boolean) =>
    unwrap<WorkAutomation>(
      await apiClient.PATCH("/v1/work/automations/{uuid}", {
        ...at(slug, uuid),
        body: { enabled },
      }),
      silent,
    ),

  remove: async (slug: string, uuid: string) =>
    unwrap<unknown>(
      await apiClient.DELETE("/v1/work/automations/{uuid}", at(slug, uuid)),
      silent,
    ),

  runs: async (slug: string, uuid: string) =>
    unwrap<WorkAutomationRun[]>(
      await apiClient.GET("/v1/work/automations/{uuid}/runs", at(slug, uuid)),
      silent,
    ),
};
