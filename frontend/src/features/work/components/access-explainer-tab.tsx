"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { Info, TriangleAlert } from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useMemo, useState } from "react";

import {
  EntityTable,
  EntityToolbar,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Badge } from "@/components/ui/badge";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { personName } from "@/features/teams/types";
import { useMemberAccess } from "@/features/work/hooks/use-access";
import { useSearchPeople } from "@/features/work/hooks/use-search-people";
import { reasonText } from "@/features/work/lib/access-text";
import type { WorkProjectAccess } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

/** "Erişim" tab: the projects a person can view, and why (TMS-14). */
export function AccessExplainerTab() {
  const { t, locale } = useLocale();
  const { user } = useAuth();
  const { can } = usePermission();
  const router = useRouter();
  const self = user?.uuid ?? "";
  const [picked, setPicked] = useState("");
  const person = picked || self;
  const [archived, setArchived] = useState(false);
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset, q } = listState.params;
  const query = useMemberAccess(person, {
    limit,
    offset,
    q,
    archived: archived || undefined,
  });
  const searchPeople = useSearchPeople();
  const mayPick =
    can(permissions.tenant.work.admin) && can(permissions.tenant.members.read);
  const initialPeople = useMemo(
    () =>
      user
        ? [
            {
              value: user.uuid,
              label: personName(user),
              description: user.email,
            },
          ]
        : [],
    [user],
  );
  const firstPage = useCallback(
    () => listState.setPagination((prev) => ({ ...prev, pageIndex: 0 })),
    [listState],
  );

  const columns = useMemo(
    () =>
      [
        createColumn<WorkProjectAccess>({
          id: "project",
          accessorFn: (row) => row.project.name,
          labelKey: "work.access.columns.project",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <span className="flex min-w-0 flex-col items-start gap-1">
              <span className="font-medium">{original.project.name}</span>
              <span className="text-muted-foreground flex flex-wrap items-center gap-2 text-xs font-normal">
                <span className="font-mono">{original.project.key}</span>
                {t(`work.projects.privacy.${original.project.privacy}`)}
              </span>
            </span>
          ),
        }),
        createColumn<WorkProjectAccess>({
          accessorKey: "level",
          labelKey: "work.access.columns.level",
          enableSorting: false,
          cell: ({ row }) => (
            <Badge variant="secondary">
              {t(`work.access.levels.${row.original.level}`)}
            </Badge>
          ),
        }),
        createColumn<WorkProjectAccess>({
          id: "reasons",
          accessorFn: (row) => row.reasons.length,
          labelKey: "work.access.columns.reasons",
          enableSorting: false,
          cell: ({ row }) => (
            <ul className="space-y-1 text-sm whitespace-normal">
              {row.original.reasons.map((reason, index) => (
                <li key={index}>
                  {reasonText(t, reason, (value) =>
                    datetime(value, undefined, locale),
                  )}
                </li>
              ))}
            </ul>
          ),
        }),
      ] as ColumnDef<WorkProjectAccess, unknown>[],
    [locale, t],
  );

  return (
    <div className="space-y-4">
      {mayPick ? (
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <Label htmlFor="work-access-person">{t("work.access.person")}</Label>
          <AsyncCombobox
            id="work-access-person"
            value={person}
            onValueChange={(next) => {
              setPicked(next);
              firstPage();
            }}
            loadOptions={searchPeople}
            initialOptions={initialPeople}
            placeholder={t("work.projects.members.add_placeholder")}
            searchPlaceholder={t("work.projects.members.add_search")}
            emptyText={t("work.access.nobody_found")}
            className="sm:max-w-sm"
          />
        </div>
      ) : (
        <p className="text-muted-foreground text-sm">
          {t("work.access.own_only")}
        </p>
      )}
      {query.data && !query.data.has_module_access ? (
        <Alert>
          <TriangleAlert />
          <AlertDescription>{t("work.access.no_module")}</AlertDescription>
        </Alert>
      ) : null}
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.project.uuid}
        // The person's project may be closed to the caller, so only own rows open.
        onRowClick={
          person === self
            ? (row) => router.push(routes.cms.workProject(row.project.uuid))
            : undefined
        }
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.access.load_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t(q ? "work.access.empty_filtered" : "work.access.empty")}
        emptyDescription=""
        total={query.data?.total ?? 0}
        state={listState.tableState}
        features={{
          viewMode: false,
          columnFilters: false,
          rowSelection: false,
        }}
        toolbarExtra={
          <>
            <Select
              value={archived ? "archived" : "active"}
              onValueChange={(next) => {
                setArchived(next === "archived");
                firstPage();
              }}
            >
              <SelectTrigger
                className="h-8 w-auto"
                aria-label={t("work.projects.filter.status")}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="active">
                  {t("work.projects.filter.active")}
                </SelectItem>
                <SelectItem value="archived">
                  {t("work.projects.filter.archived")}
                </SelectItem>
              </SelectContent>
            </Select>
            <EntityToolbar
              onRefresh={() => void query.refetch()}
              refreshDisabled={query.isFetching}
            />
          </>
        }
      />
      {mayPick ? (
        <p className="text-muted-foreground flex items-start gap-2 text-xs">
          <Info className="size-4 shrink-0" aria-hidden />
          {t("work.access.private_note")}
        </p>
      ) : null}
    </div>
  );
}
