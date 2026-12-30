import { apiClient, unwrap } from "@/lib/api/client";
import { parseContentDispositionFilename } from "@/lib/api/content-disposition";

export type WorkExportFormat = "xlsx" | "csv";

export type WorkExportPath =
  | "/v1/work/projects/export"
  | "/v1/work/projects/{uuid}/tasks/export"
  | "/v1/work/projects/{uuid}/requests/export"
  | "/v1/work/projects/{uuid}/dashboard/export"
  | "/v1/work/departments/{uuid}/dashboard/export";

/** CSV and Excel files of the work lists and dashboards (TMS-80). */
export const workExportService = {
  download: async (
    slug: string,
    path: WorkExportPath,
    uuid: string | undefined,
    query: Record<string, string | undefined>,
  ) => {
    // The five paths differ only in the filters they read, so one is typed for all.
    const result = await apiClient.GET(
      path as "/v1/work/projects/{uuid}/tasks/export",
      {
        params: {
          header: { "X-Organization": slug },
          path: { uuid: uuid ?? "" },
          query: query as { format: WorkExportFormat },
        },
        parseAs: "blob",
      },
    );
    return {
      blob: await unwrap<Blob>(result, { silent: true }),
      filename: parseContentDispositionFilename(
        result.response.headers.get("Content-Disposition"),
      ),
    };
  },
};
