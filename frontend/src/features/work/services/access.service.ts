import type {
  ListWorkAccessRequestsParams,
  WorkAccessApproval,
  WorkAccessRejection,
  WorkAccessRequest,
  WorkAccessRequestInput,
  WorkAccessRequestPage,
  WorkBreakGlass,
  WorkBreakGlassInput,
  WorkBreakGlassPage,
  WorkCustomRole,
  WorkCustomRoleCreateInput,
  WorkCustomRoleMeta,
  WorkCustomRolePage,
  WorkMemberAccess,
  WorkRoleAssignment,
  WorkRolePage,
  WorkRoleRef,
  WorkRoleScope,
  WorkTemporaryAccess,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

type Options = { silent?: boolean };

/** Largest page the API gives. */
const PAGE = 100;

const header = (slug: string) => ({ "X-Organization": slug });

/** Reads every page of a list. */
async function all<T>(
  load: (offset: number) => Promise<{ items: T[]; total: number }>,
): Promise<T[]> {
  const items: T[] = [];
  for (;;) {
    const page = await load(items.length);
    items.push(...page.items);
    if (!page.items.length || items.length >= page.total) return items;
  }
}

const rolePath = (ref: WorkRoleRef) => ({
  scope: ref.scope.type,
  uuid: ref.scope.uuid,
  role: ref.role,
  subject: ref.subject.type,
  subjectUuid: ref.subject.uuid,
});

/** Roles, reasons, break-glass access and access requests of work management (TMS-14, TMS-62). */
export const accessService = {
  member: async (
    slug: string,
    userUuid: string,
    query: { limit: number; offset: number; q?: string; archived?: boolean },
    options?: Options,
  ) => {
    const result = await apiClient.GET("/v1/work/members/{userUuid}/access", {
      params: { header: header(slug), path: { userUuid }, query },
    });
    return unwrap<WorkMemberAccess>(result, options);
  },

  roles: (slug: string, scope: WorkRoleScope, options?: Options) =>
    all<WorkRoleAssignment>(async (offset) => {
      const result = await apiClient.GET(
        "/v1/work/scopes/{scope}/{uuid}/roles",
        {
          params: {
            header: header(slug),
            path: { scope: scope.type, uuid: scope.uuid },
            query: { limit: PAGE, offset },
          },
        },
      );
      return unwrap<WorkRolePage>(result, options);
    }),

  /** Without `temporary` the role is permanent. */
  grant: async (
    slug: string,
    ref: WorkRoleRef,
    temporary?: WorkTemporaryAccess,
  ) => {
    const result = await apiClient.PUT(
      "/v1/work/scopes/{scope}/{uuid}/roles/{role}/{subject}/{subjectUuid}",
      {
        params: { header: header(slug), path: rolePath(ref) },
        body: { temporary },
      },
    );
    return unwrap(result);
  },

  revoke: async (slug: string, ref: WorkRoleRef) => {
    const result = await apiClient.DELETE(
      "/v1/work/scopes/{scope}/{uuid}/roles/{role}/{subject}/{subjectUuid}",
      { params: { header: header(slug), path: rolePath(ref) } },
    );
    return unwrap(result);
  },

  customRoles: (slug: string, department: string, options?: Options) =>
    all<WorkCustomRole>(async (offset) => {
      const result = await apiClient.GET("/v1/work/departments/{uuid}/roles", {
        params: {
          header: header(slug),
          path: { uuid: department },
          query: { limit: PAGE, offset },
        },
      });
      return unwrap<WorkCustomRolePage>(result, options);
    }),

  customRoleMeta: async (slug: string, uuid: string, options?: Options) => {
    const result = await apiClient.GET(
      "/v1/work/departments/{uuid}/roles/meta",
      { params: { header: header(slug), path: { uuid } } },
    );
    return unwrap<WorkCustomRoleMeta>(result, options);
  },

  /** Changes the role with `uuid`, or adds one to the department. */
  saveCustomRole: async (
    slug: string,
    department: string,
    uuid: string | undefined,
    body: WorkCustomRoleCreateInput,
    options?: Options,
  ) => {
    const result = uuid
      ? await apiClient.PATCH("/v1/work/roles/{uuid}", {
          params: { header: header(slug), path: { uuid } },
          body,
        })
      : await apiClient.POST("/v1/work/departments/{uuid}/roles", {
          params: { header: header(slug), path: { uuid: department } },
          body,
        });
    return unwrap<WorkCustomRole>(result, options);
  },

  removeCustomRole: async (slug: string, uuid: string) => {
    const result = await apiClient.DELETE("/v1/work/roles/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap(result);
  },

  breakGlass: async (
    slug: string,
    query: { limit: number; offset: number },
    options?: Options,
  ) => {
    const result = await apiClient.GET("/v1/work/break-glass", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkBreakGlassPage>(result, options);
  },

  openBreakGlass: async (
    slug: string,
    body: WorkBreakGlassInput,
    options?: Options,
  ) => {
    const result = await apiClient.POST("/v1/work/break-glass", {
      params: { header: header(slug) },
      body,
      // The client repeats the request after a step-up; a sent body cannot be
      // sent again, so a copy goes out first.
      fetch: (request) => fetch(request.clone()),
    });
    return unwrap<WorkBreakGlass>(result, options);
  },

  closeBreakGlass: async (slug: string, uuid: string) => {
    const result = await apiClient.POST("/v1/work/break-glass/{uuid}/revoke", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkBreakGlass>(result);
  },

  accessRequests: async (
    slug: string,
    query: ListWorkAccessRequestsParams,
    options?: Options,
  ) => {
    const result = await apiClient.GET("/v1/work/access-requests", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkAccessRequestPage>(result, options);
  },

  requestAccess: async (
    slug: string,
    project: string,
    body: WorkAccessRequestInput,
    options?: Options,
  ) => {
    const result = await apiClient.POST(
      "/v1/work/projects/{uuid}/access-requests",
      { params: { header: header(slug), path: { uuid: project } }, body },
    );
    return unwrap<WorkAccessRequest>(result, options);
  },

  approveRequest: async (
    slug: string,
    uuid: string,
    body: WorkAccessApproval,
    options?: Options,
  ) => {
    const result = await apiClient.POST(
      "/v1/work/access-requests/{uuid}/approve",
      { params: { header: header(slug), path: { uuid } }, body },
    );
    return unwrap<WorkAccessRequest>(result, options);
  },

  rejectRequest: async (
    slug: string,
    uuid: string,
    body: WorkAccessRejection,
    options?: Options,
  ) => {
    const result = await apiClient.POST(
      "/v1/work/access-requests/{uuid}/reject",
      { params: { header: header(slug), path: { uuid } }, body },
    );
    return unwrap<WorkAccessRequest>(result, options);
  },

  cancelRequest: async (slug: string, uuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/access-requests/{uuid}/cancel",
      { params: { header: header(slug), path: { uuid } } },
    );
    return unwrap<WorkAccessRequest>(result);
  },
};
