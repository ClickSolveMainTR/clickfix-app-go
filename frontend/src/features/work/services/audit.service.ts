import type {
  WorkAuditFacet,
  WorkAuditFilters,
  WorkAuditPage,
  WorkAuditVerification,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";
import { parseContentDispositionFilename } from "@/lib/api/content-disposition";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** The append-only audit log (TMS-81). Every call but `facets` is recorded in it. */
export const auditService = {
  list: async (
    slug: string,
    query: WorkAuditFilters & {
      limit: number;
      offset: number;
      max_seq?: number;
    },
  ) =>
    unwrap<WorkAuditPage>(
      await apiClient.GET("/v1/work/audit", {
        params: { header: header(slug), query },
      }),
      silent,
    ),

  facets: async (slug: string) =>
    unwrap<{ items: WorkAuditFacet[] }>(
      await apiClient.GET("/v1/work/audit/facets", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  verify: async (slug: string) =>
    unwrap<WorkAuditVerification>(
      await apiClient.GET("/v1/work/audit/verify", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  export: async (slug: string, query: WorkAuditFilters) => {
    const result = await apiClient.GET("/v1/work/audit/export", {
      params: { header: header(slug), query },
      parseAs: "blob",
    });
    return {
      blob: await unwrap<Blob>(result, silent),
      filename: parseContentDispositionFilename(
        result.response.headers.get("Content-Disposition"),
      ),
    };
  },
};
