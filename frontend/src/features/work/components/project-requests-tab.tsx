"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { Plus } from "lucide-react";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import {
  EntityTable,
  EntityToolbar,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { Button } from "@/components/ui/button";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { ProjectMailboxes } from "@/features/work/components/project-mailboxes";
import { RequestCreateDialog } from "@/features/work/components/request-create-dialog";
import { TaskProgressBadge } from "@/features/work/components/request-tasks";
import { ItemChip } from "@/features/work/components/task-parts";
import { ProjectWaitingRequests } from "@/features/work/components/waiting-requests";
import { WorkExportMenu } from "@/features/work/components/work-export-menu";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import { useRequestsList } from "@/features/work/hooks/use-requests";
import type {
  WorkConfigItem,
  WorkProjectDetail,
  WorkRequest,
} from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

type Option = { value: string; label: string };

const toOptions = (items: WorkConfigItem[] | undefined): Option[] =>
  (items ?? []).map(({ uuid, name }) => ({ value: uuid, label: name }));

function useRequestsColumns(statuses: Option[], categories: Option[]) {
  const { t, locale } = useLocale();
  return useMemo(() => {
    const none = <span className="text-muted-foreground">–</span>;
    return [
      createColumn<WorkRequest>({
        id: "number",
        accessorKey: "number",
        labelKey: "work.requests.fields.number",
        enableSorting: false,
        cell: ({ row }) => (
          <span className="text-muted-foreground tabular-nums">
            #{row.original.number}
          </span>
        ),
      }),
      createColumn<WorkRequest>({
        id: "subject",
        accessorKey: "subject",
        labelKey: "work.requests.fields.subject",
        enableSorting: false,
        gridPrimary: true,
        cell: ({ row: { original: request } }) => (
          <span className="flex min-w-0 flex-col">
            <span className="truncate font-medium">
              {request.subject || t("work.requests.no_subject")}
            </span>
            <span className="text-muted-foreground truncate text-xs">
              {request.contact.name}
              {request.company ? ` · ${request.company.name}` : ""}
            </span>
          </span>
        ),
      }),
      createColumn<WorkRequest>({
        id: "status",
        accessorFn: (request) => request.status.name,
        labelKey: "work.requests.fields.status",
        enableSorting: false,
        filterVariant: "faceted",
        filterOptions: statuses,
        gridSecondary: true,
        cell: ({ row }) => <ItemChip item={row.original.status} />,
      }),
      createColumn<WorkRequest>({
        id: "category",
        accessorFn: (request) => request.category?.name ?? "",
        labelKey: "work.requests.fields.category",
        enableSorting: false,
        filterVariant: "faceted",
        filterOptions: categories,
        cell: ({ row }) =>
          row.original.category ? (
            <ItemChip item={row.original.category} />
          ) : (
            none
          ),
      }),
      createColumn<WorkRequest>({
        id: "tasks",
        accessorFn: (request) => request.tasks.total,
        labelKey: "work.request_tasks.title",
        enableSorting: false,
        cell: ({ row }) =>
          row.original.tasks.total ? (
            <TaskProgressBadge progress={row.original.tasks} />
          ) : (
            none
          ),
      }),
      createColumn<WorkRequest>({
        id: "assignee",
        accessorFn: (request) => request.assignee?.name ?? "",
        labelKey: "work.requests.fields.assignee",
        enableSorting: false,
        cell: ({ row }) =>
          row.original.assignee ? (
            <span className="truncate">
              {`${row.original.assignee.name} ${row.original.assignee.surname}`.trim()}
            </span>
          ) : (
            none
          ),
      }),
      createColumn<WorkRequest>({
        id: "department",
        accessorFn: (request) => request.department?.name ?? "",
        labelKey: "work.requests.fields.department",
        enableSorting: false,
        defaultHidden: true,
        cell: ({ row }) => row.original.department?.name ?? none,
      }),
      createColumn<WorkRequest>({
        id: "last_message_at",
        accessorKey: "last_message_at",
        labelKey: "work.requests.fields.last_message_at",
        enableSorting: false,
        cell: ({ row }) =>
          row.original.last_message_at
            ? datetime(row.original.last_message_at, undefined, locale)
            : none,
      }),
    ] as ColumnDef<WorkRequest, unknown>[];
  }, [categories, locale, statuses, t]);
}

/** The requests of a project the viewer also sees in the inbox (TMS-46). */
export function ProjectRequestsTab({
  project,
  canEdit,
}: {
  project: WorkProjectDetail;
  canEdit: boolean;
}) {
  const { t } = useLocale();
  const router = useRouter();
  const { can } = usePermission();
  const [creating, setCreating] = useState(false);
  const list = useServerListState({ initialSort: "", initialPageSize: 20 });
  const config = useWorkConfig({ type: "project", uuid: project.uuid }).data;
  const statuses = useMemo(
    () => toOptions(config?.request_statuses.items),
    [config],
  );
  const categories = useMemo(
    () => toOptions(config?.request_categories.items),
    [config],
  );
  const columns = useRequestsColumns(statuses, categories);

  const { limit, offset, q } = list.params;
  const filter = (id: string) => {
    const value = list.columnFilters.find((item) => item.id === id)?.value;
    return Array.isArray(value) && value.length ? value.join(",") : undefined;
  };
  const filters = {
    q: q || undefined,
    status: filter("status"),
    category: filter("category"),
  };
  const query = useRequestsList(project.uuid, { limit, offset, ...filters });
  const filtered = Object.values(filters).some(Boolean);
  const open = (uuid: string) => router.push(`${routes.cms.inbox}?c=${uuid}`);
  const mayCreate =
    canEdit &&
    can(permissions.tenant.conversations.manage) &&
    can(permissions.tenant.contacts.read) &&
    can(permissions.tenant.channels.read);

  return (
    <>
      <ProjectMailboxes project={project.uuid} />
      <ProjectWaitingRequests project={project.uuid} canEdit={canEdit} />
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(request) => request.uuid}
        onRowClick={(request) => open(request.uuid)}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.requests.load_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t(
          filtered
            ? "work.requests.empty_filtered_title"
            : "work.requests.empty_title",
        )}
        emptyDescription={t(
          filtered
            ? "work.requests.empty_filtered_description"
            : "work.requests.empty_description",
        )}
        searchPlaceholder={t("work.requests.search")}
        total={query.data?.total ?? 0}
        state={list.tableState}
        features={{ persistKey: "tenant-work-requests-v1", multiSort: false }}
        toolbarExtra={
          <>
            {mayCreate ? (
              <Button
                type="button"
                size="sm"
                className="h-9"
                onClick={() => setCreating(true)}
              >
                <Plus className="size-4" />
                {t("work.requests.create")}
              </Button>
            ) : null}
            <WorkExportMenu
              path="/v1/work/projects/{uuid}/requests/export"
              uuid={project.uuid}
              query={filters}
              total={query.data?.total}
            />
            <EntityToolbar
              onRefresh={() => void query.refetch()}
              refreshDisabled={query.isFetching}
            />
          </>
        }
      />
      {creating ? (
        <RequestCreateDialog
          project={project}
          categories={config?.request_categories.items ?? []}
          onClose={() => setCreating(false)}
          onCreated={open}
        />
      ) : null}
    </>
  );
}
