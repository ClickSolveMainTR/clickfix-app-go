import type {
  WorkMCPApproval,
  WorkMCPApprovalPage,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const silent = { silent: true };
const header = (slug: string) => ({ "X-Organization": slug });

/**
 * Requests of the caller's MCP connections (TMS-66, TMS-70): private project
 * access and sensitive tool calls. Only the person who asked decides, here;
 * approving needs a recent step-up, which the API client asks for.
 */
export const mcpApprovalsService = {
  list: async (
    slug: string,
    query: {
      limit: number;
      offset: number;
      status?: WorkMCPApproval["status"];
    },
  ) => {
    const result = await apiClient.GET("/v1/work/mcp-approvals", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkMCPApprovalPage>(result, silent);
  },

  approve: async (slug: string, uuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/mcp-approvals/{uuid}/approve",
      { params: { header: header(slug), path: { uuid } } },
    );
    return unwrap<WorkMCPApproval>(result);
  },

  reject: async (slug: string, uuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/mcp-approvals/{uuid}/reject",
      {
        params: { header: header(slug), path: { uuid } },
        body: {},
      },
    );
    return unwrap<WorkMCPApproval>(result);
  },
};
