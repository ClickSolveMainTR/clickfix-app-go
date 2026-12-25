"use client";

import type {
  ColumnDef,
  OnChangeFn,
  PaginationState,
} from "@tanstack/react-table";
import { Download, FileJson } from "lucide-react";
import { notFound } from "next/navigation";
import { useMemo, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import {
  EntityPage,
  EntityTable,
  EntityToolbar,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DatePicker } from "@/components/ui/date-picker";
import { Label } from "@/components/ui/label";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Switch } from "@/components/ui/switch";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { activityLabel } from "@/features/audit/audit";
import { AuditVerificationCard } from "@/features/work/components/audit-verification-card";
import {
  useAuditLog,
  useAuditLogExport,
  useAuditLogFacets,
  useAuditPeople,
  useMayReadAudit,
} from "@/features/work/hooks/use-audit";
import {
  dayRange,
  maxSeqOf,
  type PageAnchor,
} from "@/features/work/lib/audit-log";
import type { WorkAuditEvent, WorkAuditFilters } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";
import { appToast } from "@/providers/toast-provider";

/** Resource of the records about reading the log itself. */
const READS = "work.audit";
/** The API exports the newest records up to this many. */
const MAX_EXPORT = 10_000;

function Details({ event }: { event: WorkAuditEvent }) {
  const { t } = useLocale();
  const rows = [
    ["resource_uuid", event.resource_uuid],
    ["impersonator_uuid", event.impersonator_uuid],
    ["request_id", event.request_id],
    ["hash", event.hash],
  ].filter(([, value]) => value);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button type="button" variant="ghost" size="sm" className="h-7 gap-1">
          <FileJson className="size-3.5" />
          {t("work.audit.details.open")}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-96 max-w-[90vw] space-y-3">
        <dl className="space-y-2 text-xs">
          {rows.map(([key, value]) => (
            <div key={key}>
              <dt className="text-muted-foreground">
                {t(`work.audit.details.${key}`)}
              </dt>
              <dd className="font-mono break-all">{value}</dd>
            </div>
          ))}
        </dl>
        {Object.keys(event.payload).length ? (
          <pre className="bg-muted max-h-60 overflow-auto rounded-md p-3 text-xs">
            {JSON.stringify(event.payload, null, 2)}
          </pre>
        ) : null}
      </PopoverContent>
    </Popover>
  );
}

/**
 * `/work/audit`: the append-only audit log of work management and whether its
 * hash chain holds (TMS-81). Looking at it is recorded too.
 */
export function WorkAuditPage() {
  const { t, locale } = useLocale();
  const { can } = usePermission();
  const mayRead = useMayReadAudit();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 50,
  });
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [showReads, setShowReads] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [anchor, setAnchor] = useState<PageAnchor | null>(null);
  const facets = useAuditLogFacets();
  const people = useAuditPeople();
  const exportCsv = useAuditLogExport();

  const filters = useMemo<WorkAuditFilters>(() => {
    const column = (id: string) => {
      const value = listState.columnFilters.find((f) => f.id === id)?.value;
      return Array.isArray(value) && value.length ? value.join(",") : undefined;
    };
    return {
      actor: column("actor"),
      resource: column("resource"),
      action: column("action"),
      ...dayRange(from, to),
      hide_reads: showReads ? undefined : true,
    };
  }, [from, listState.columnFilters, showReads, to]);
  const filterKey = JSON.stringify(filters);

  const { limit, offset } = listState.params;
  const listQuery = useAuditLog(
    { ...filters, limit, offset, max_seq: maxSeqOf(anchor, filterKey, offset) },
    refresh,
  );
  const items = listQuery.data?.items ?? [];
  const total = listQuery.data?.total ?? 0;

  // The API answers 404 when the organization has the module off.
  if (isApiError(listQuery.error) && listQuery.error.isNotFound) notFound();

  const firstPage = () =>
    listState.setPagination((prev) => ({ ...prev, pageIndex: 0 }));
  const onPaginationChange: OnChangeFn<PaginationState> = (updater) => {
    // Leaving the first page: the following ones stay at what it showed.
    if (offset === 0 && items.length && !listQuery.isPlaceholderData) {
      setAnchor({ filters: filterKey, seq: items[0].seq });
    }
    listState.onPaginationChange(updater);
  };

  const shownFacets = useMemo(
    () =>
      (facets.data?.items ?? []).filter(
        (facet) => showReads || facet.resource !== READS,
      ),
    [facets.data?.items, showReads],
  );
  const resourceOptions = useMemo(
    () =>
      shownFacets.map(({ resource }) => ({
        value: resource,
        label: activityLabel(t, "resources", resource),
      })),
    [shownFacets, t],
  );
  const actionOptions = useMemo(() => {
    const chosen = filters.resource?.split(",");
    return shownFacets
      .filter(({ resource }) => !chosen || chosen.includes(resource))
      .flatMap(({ actions }) => actions)
      .map((value) => ({ value, label: activityLabel(t, "actions", value) }));
  }, [filters.resource, shownFacets, t]);
  const actorOptions = useMemo(
    () =>
      (people.data?.items ?? []).map(({ user }) => ({
        value: user.uuid,
        label: `${user.name} ${user.surname}`.trim() || user.email,
      })),
    [people.data?.items],
  );

  const columns = useMemo(() => {
    const actorName = ({ actor }: WorkAuditEvent) =>
      `${actor.name} ${actor.surname}`.trim() ||
      actor.email ||
      t(`work.audit.actors.${actor.type}`);
    return [
      createColumn<WorkAuditEvent>({
        accessorKey: "seq",
        labelKey: "work.audit.columns.seq",
        enableSorting: false,
        cell: ({ row }) => (
          <span className="text-muted-foreground tabular-nums">
            {row.original.seq}
          </span>
        ),
      }),
      createColumn<WorkAuditEvent>({
        accessorKey: "created_at",
        labelKey: "work.audit.columns.created_at",
        enableSorting: false,
        cell: ({ row }) => (
          <span className="whitespace-nowrap tabular-nums">
            {datetime(row.original.created_at, "dd.MM.yyyy HH:mm:ss", locale)}
          </span>
        ),
      }),
      createColumn<WorkAuditEvent>({
        id: "actor",
        accessorFn: actorName,
        labelKey: "work.audit.columns.actor",
        enableSorting: false,
        gridSecondary: true,
        ...(actorOptions.length
          ? { filterVariant: "faceted" as const, filterOptions: actorOptions }
          : { enableColumnFilter: false }),
        cell: ({ row }) => {
          const event = row.original;
          const badges = [
            event.via_support && "via_support",
            event.impersonator_uuid && "impersonated",
            event.payload.break_glass_uuid && "break_glass",
          ].filter((badge): badge is string => Boolean(badge));
          return (
            <span className="flex min-w-0 flex-wrap items-center gap-1.5">
              <span className="truncate">{actorName(event)}</span>
              {badges.map((badge) => (
                <Badge key={badge} variant="warning" className="shrink-0">
                  {t(`work.audit.badges.${badge}`)}
                </Badge>
              ))}
            </span>
          );
        },
      }),
      createColumn<WorkAuditEvent>({
        accessorKey: "action",
        labelKey: "work.audit.columns.action",
        enableSorting: false,
        gridPrimary: true,
        filterVariant: "faceted",
        filterOptions: actionOptions,
        cell: ({ row }) => (
          <span className="font-medium" title={row.original.action}>
            {activityLabel(t, "actions", row.original.action)}
          </span>
        ),
      }),
      createColumn<WorkAuditEvent>({
        accessorKey: "resource",
        labelKey: "work.audit.columns.resource",
        enableSorting: false,
        filterVariant: "faceted",
        filterOptions: resourceOptions,
        cell: ({ row }) => {
          // A task or project is best known by its code.
          const code = row.original.payload.code ?? row.original.payload.key;
          return (
            <span title={row.original.resource}>
              {activityLabel(t, "resources", row.original.resource)}
              {typeof code === "string" ? (
                <span className="text-muted-foreground"> · {code}</span>
              ) : null}
            </span>
          );
        },
      }),
      createColumn<WorkAuditEvent>({
        accessorKey: "client",
        labelKey: "work.audit.columns.client",
        enableSorting: false,
        enableColumnFilter: false,
        defaultHidden: true,
        cell: ({ row }) => t(`work.audit.clients.${row.original.client}`),
      }),
      createColumn<WorkAuditEvent>({
        id: "details",
        accessorFn: () => "",
        labelKey: "work.audit.columns.details",
        enableSorting: false,
        enableColumnFilter: false,
        cell: ({ row }) => <Details event={row.original} />,
      }),
    ] as ColumnDef<WorkAuditEvent, unknown>[];
  }, [actionOptions, actorOptions, locale, resourceOptions, t]);

  const title = t("work.audit.page_title");
  const empty =
    listState.columnFilters.length || from || to ? "empty_filtered" : "empty";

  return (
    <EntityPage
      title={title}
      description={t("work.audit.page_description")}
      permission={permissions.tenant.work.access}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: title },
      ]}
    >
      {mayRead ? (
        <>
          <AuditVerificationCard />
          <EntityTable
            columns={columns}
            data={items}
            getRowId={(row) => row.uuid}
            isLoading={listQuery.isLoading}
            isError={listQuery.isError}
            errorDescription={t("work.audit.load_failed")}
            onRetry={() => void listQuery.refetch()}
            emptyTitle={t(`work.audit.${empty}_title`)}
            emptyDescription={t(`work.audit.${empty}_description`)}
            total={total}
            state={{ ...listState.tableState, onPaginationChange }}
            features={{
              persistKey: "tenant-work-audit-v1",
              globalFilter: false,
              sorting: false,
              rowSelection: false,
            }}
            toolbarExtra={
              <>
                <DatePicker
                  value={from}
                  onChange={(day) => {
                    setFrom(day);
                    firstPage();
                  }}
                  placeholder={t("work.audit.from")}
                  className="w-40"
                />
                <DatePicker
                  value={to}
                  onChange={(day) => {
                    setTo(day);
                    firstPage();
                  }}
                  placeholder={t("work.audit.to")}
                  className="w-40"
                />
                {from || to ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      setFrom("");
                      setTo("");
                      firstPage();
                    }}
                  >
                    {t("work.audit.clear_dates")}
                  </Button>
                ) : null}
                <Label className="flex items-center gap-2 text-sm font-normal">
                  <Switch
                    checked={showReads}
                    onCheckedChange={(checked) => {
                      setShowReads(checked);
                      firstPage();
                    }}
                  />
                  {t("work.audit.show_reads")}
                </Label>
                {can(permissions.tenant.audit.export) ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={exportCsv.isPending}
                    onClick={() =>
                      exportCsv.mutate(filters, {
                        onSuccess: () => {
                          if (total > MAX_EXPORT) {
                            appToast.info(t("work.audit.export_truncated"));
                          }
                        },
                        onError: () =>
                          appToast.error(t("work.audit.export_failed")),
                      })
                    }
                  >
                    <Download className="size-4" />
                    {t("work.audit.export_csv")}
                  </Button>
                ) : null}
                <EntityToolbar
                  onRefresh={() => {
                    setRefresh((n) => n + 1);
                    firstPage();
                  }}
                  refreshDisabled={listQuery.isFetching}
                />
              </>
            }
          />
        </>
      ) : (
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.audit.forbidden")}
        />
      )}
    </EntityPage>
  );
}
