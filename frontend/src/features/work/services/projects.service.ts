import type {
  ListWorkProjectsParams,
  WorkEnvironmentMonitor,
  WorkEnvironmentMonitorInput,
  WorkMonitorOption,
  WorkMonitorEvent,
  WorkNewUptimeWebhook,
  WorkUptimeWebhook,
  WorkGitRepository,
  WorkLinkedGitRepository,
  WorkProjectDetail,
  WorkProjectEnvironment,
  WorkProjectEnvironmentInput,
  WorkProjectInput,
  WorkProjectMember,
  WorkProjectMemberPage,
  WorkProjectPage,
  WorkProjectRole,
  WorkProjectSla,
  WorkTemporaryAccess,
  WorkOutageSetting,
  WorkOutageSettingInput,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

type Options = { silent?: boolean };

/** Largest page the API gives. */
const PAGE = 100;

const header = (slug: string) => ({ "X-Organization": slug });

/** Projects of one organization (`X-Organization`, TMS-20). */
export const projectsService = {
  list: async (
    slug: string,
    query: ListWorkProjectsParams,
    options?: { silent?: boolean },
  ) => {
    const result = await apiClient.GET("/v1/work/projects", {
      params: { header: { "X-Organization": slug }, query },
    });
    return unwrap<WorkProjectPage>(result, options);
  },

  create: async (
    slug: string,
    body: WorkProjectInput,
    options?: { silent?: boolean },
  ) => {
    const result = await apiClient.POST("/v1/work/projects", {
      params: { header: { "X-Organization": slug } },
      body,
    });
    return unwrap<WorkProjectDetail>(result, options);
  },

  get: async (slug: string, uuid: string, options?: Options) => {
    const result = await apiClient.GET("/v1/work/projects/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkProjectDetail>(result, options);
  },

  update: async (
    slug: string,
    uuid: string,
    body: WorkProjectInput,
    options?: Options,
  ) => {
    const result = await apiClient.PATCH("/v1/work/projects/{uuid}", {
      params: { header: header(slug), path: { uuid } },
      body,
    });
    return unwrap<WorkProjectDetail>(result, options);
  },

  setDepartments: async (
    slug: string,
    uuid: string,
    department_uuids: string[],
    options?: Options,
  ) => {
    const result = await apiClient.PUT("/v1/work/projects/{uuid}/departments", {
      params: { header: header(slug), path: { uuid } },
      body: { department_uuids },
    });
    return unwrap<WorkProjectDetail>(result, options);
  },

  setArchived: async (slug: string, uuid: string, archived: boolean) => {
    const init = { params: { header: header(slug), path: { uuid } } };
    const result = archived
      ? await apiClient.POST("/v1/work/projects/{uuid}/archive", init)
      : await apiClient.POST("/v1/work/projects/{uuid}/unarchive", init);
    return unwrap<WorkProjectDetail>(result);
  },

  /** Every direct member; the API gives them in pages. */
  members: async (slug: string, uuid: string, options?: Options) => {
    const members: WorkProjectMember[] = [];
    for (;;) {
      const result = await apiClient.GET("/v1/work/projects/{uuid}/members", {
        params: {
          header: header(slug),
          path: { uuid },
          query: { limit: PAGE, offset: members.length },
        },
      });
      const page = await unwrap<WorkProjectMemberPage>(result, options);
      members.push(...page.items);
      if (!page.items.length || members.length >= page.total) return members;
    }
  },

  /** Without `temporary` the membership is permanent. */
  setMember: async (
    slug: string,
    uuid: string,
    userUuid: string,
    role: WorkProjectRole,
    temporary?: WorkTemporaryAccess,
  ) => {
    const result = await apiClient.PUT(
      "/v1/work/projects/{uuid}/members/{userUuid}",
      {
        params: { header: header(slug), path: { uuid, userUuid } },
        body: { role, temporary },
      },
    );
    return unwrap(result);
  },

  removeMember: async (slug: string, uuid: string, userUuid: string) => {
    const result = await apiClient.DELETE(
      "/v1/work/projects/{uuid}/members/{userUuid}",
      { params: { header: header(slug), path: { uuid, userUuid } } },
    );
    return unwrap(result);
  },

  monitors: async (slug: string, uuid: string) => {
    const data = await unwrap<{ items: WorkEnvironmentMonitor[] }>(
      await apiClient.GET("/v1/work/projects/{uuid}/monitors", {
        params: { header: header(slug), path: { uuid } },
      }),
      { silent: true },
    );
    return data.items;
  },

  monitorOptions: async (slug: string, uuid: string) => {
    const data = await unwrap<{ items: WorkMonitorOption[] }>(
      await apiClient.GET("/v1/work/projects/{uuid}/monitor-options", {
        params: { header: header(slug), path: { uuid } },
      }),
      { silent: true },
    );
    return data.items;
  },

  linkMonitor: async (
    slug: string,
    uuid: string,
    envUuid: string,
    body: WorkEnvironmentMonitorInput,
  ) =>
    unwrap<WorkEnvironmentMonitor>(
      await apiClient.POST(
        "/v1/work/projects/{uuid}/environments/{envUuid}/monitors",
        { params: { header: header(slug), path: { uuid, envUuid } }, body },
      ),
      { silent: true },
    ),

  unlinkMonitor: async (slug: string, uuid: string, monitorUuid: string) => {
    const result = await apiClient.DELETE(
      "/v1/work/projects/{uuid}/monitors/{monitorUuid}",
      { params: { header: header(slug), path: { uuid, monitorUuid } } },
    );
    return unwrap(result);
  },

  monitorEvents: async (slug: string, uuid: string) => {
    const data = await unwrap<{ items: WorkMonitorEvent[] }>(
      await apiClient.GET("/v1/work/projects/{uuid}/monitor-events", {
        params: { header: header(slug), path: { uuid } },
      }),
      { silent: true },
    );
    return data.items;
  },

  uptimeWebhook: async (slug: string, uuid: string) => {
    const data = await unwrap<{ webhook: WorkUptimeWebhook | null }>(
      await apiClient.GET("/v1/work/projects/{uuid}/uptime-webhook", {
        params: { header: header(slug), path: { uuid } },
      }),
      { silent: true },
    );
    return data.webhook;
  },

  createUptimeWebhook: async (slug: string, uuid: string) =>
    unwrap<WorkNewUptimeWebhook>(
      await apiClient.POST("/v1/work/projects/{uuid}/uptime-webhook", {
        params: { header: header(slug), path: { uuid } },
      }),
      { silent: true },
    ),

  deleteUptimeWebhook: async (slug: string, uuid: string) => {
    const result = await apiClient.DELETE(
      "/v1/work/projects/{uuid}/uptime-webhook",
      { params: { header: header(slug), path: { uuid } } },
    );
    return unwrap(result);
  },

  outageSetting: async (slug: string, uuid: string) => {
    const data = await unwrap<{ setting: WorkOutageSetting | null }>(
      await apiClient.GET("/v1/work/projects/{uuid}/outage-requests", {
        params: { header: header(slug), path: { uuid } },
      }),
      { silent: true },
    );
    return data.setting;
  },

  putOutageSetting: async (
    slug: string,
    uuid: string,
    body: WorkOutageSettingInput,
  ) =>
    unwrap(
      await apiClient.PUT("/v1/work/projects/{uuid}/outage-requests", {
        params: { header: header(slug), path: { uuid } },
        body,
      }),
    ),

  deleteOutageSetting: async (slug: string, uuid: string) =>
    unwrap(
      await apiClient.DELETE("/v1/work/projects/{uuid}/outage-requests", {
        params: { header: header(slug), path: { uuid } },
      }),
    ),

  repositories: async (slug: string, uuid: string) => {
    const data = await unwrap<{ items: WorkGitRepository[] }>(
      await apiClient.GET("/v1/work/projects/{uuid}/repositories", {
        params: { header: header(slug), path: { uuid } },
      }),
      { silent: true },
    );
    return data.items;
  },

  linkRepository: async (slug: string, uuid: string, repository: string) =>
    unwrap<WorkLinkedGitRepository>(
      await apiClient.POST("/v1/work/projects/{uuid}/repositories", {
        params: { header: header(slug), path: { uuid } },
        body: { repository },
      }),
      { silent: true },
    ),

  unlinkRepository: async (slug: string, uuid: string, repoUuid: string) => {
    const result = await apiClient.DELETE(
      "/v1/work/projects/{uuid}/repositories/{repoUuid}",
      { params: { header: header(slug), path: { uuid, repoUuid } } },
    );
    return unwrap(result);
  },

  /** The SLA policy of the requests of a project. */
  sla: async (slug: string, uuid: string) => {
    const result = await apiClient.GET("/v1/work/projects/{uuid}/sla-policy", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkProjectSla>(result, { silent: true });
  },

  setSla: async (slug: string, uuid: string, policy: string | null) => {
    const result = await apiClient.PUT("/v1/work/projects/{uuid}/sla-policy", {
      params: { header: header(slug), path: { uuid } },
      body: { policy_uuid: policy },
    });
    return unwrap<WorkProjectSla>(result);
  },

  /** Adds an environment, or changes the one with `envUuid`. */
  saveEnvironment: async (
    slug: string,
    uuid: string,
    envUuid: string | undefined,
    body: WorkProjectEnvironmentInput,
    options?: Options,
  ) => {
    const result = envUuid
      ? await apiClient.PATCH(
          "/v1/work/projects/{uuid}/environments/{envUuid}",
          {
            params: { header: header(slug), path: { uuid, envUuid } },
            body,
          },
        )
      : await apiClient.POST("/v1/work/projects/{uuid}/environments", {
          params: { header: header(slug), path: { uuid } },
          body,
        });
    return unwrap<WorkProjectEnvironment>(result, options);
  },

  removeEnvironment: async (slug: string, uuid: string, envUuid: string) => {
    const result = await apiClient.DELETE(
      "/v1/work/projects/{uuid}/environments/{envUuid}",
      { params: { header: header(slug), path: { uuid, envUuid } } },
    );
    return unwrap(result);
  },
};
