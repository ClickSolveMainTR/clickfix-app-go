"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { UserMinus, UserPlus } from "lucide-react";
import { useCallback, useMemo, useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import {
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { permissions } from "@/config/permissions";
import {
  useDepartmentMembers,
  useSetDepartmentMember,
} from "@/features/departments/hooks/use-departments";
import type { DepartmentMember } from "@/features/departments/types";
import { personName } from "@/features/teams/types";
import { useTenant } from "@/features/tenant";
import { tenantMembersService } from "@/features/tenant-members/services/tenant-members.service";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

/** Direct members of a department: list, add from the organization, remove. */
export function DepartmentMembersTab({ uuid }: { uuid: string }) {
  const { t, locale } = useLocale();
  const { slug } = useTenant();
  const { can } = usePermission();
  const canWrite = can(permissions.tenant.departments.write);
  const canPick = canWrite && can(permissions.tenant.members.read);
  const listState = useServerListState({ initialPageSize: 20 });
  const { limit, offset } = listState.params;
  const query = useDepartmentMembers(uuid, { limit, offset });
  const setMember = useSetDepartmentMember(uuid);
  const [picked, setPicked] = useState("");
  const [removing, setRemoving] = useState<DepartmentMember | null>(null);

  const searchMembers = useCallback(
    async (q: string) => {
      const page = await tenantMembersService.list(slug, {
        limit: 20,
        offset: 0,
        sort: "name",
        ...(q.trim() ? { q: q.trim() } : {}),
      });
      return page.items.map((m) => ({
        value: m.user.uuid,
        label: personName(m.user),
        description: m.user.email,
      }));
    },
    [slug],
  );

  const columns = useMemo(
    () =>
      [
        createColumn<DepartmentMember>({
          id: "name",
          accessorFn: personName,
          labelKey: "departments.members.column",
          gridPrimary: true,
          cell: ({ row }) => (
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">
                {personName(row.original)}
              </p>
              <p className="text-muted-foreground truncate text-xs font-normal">
                {row.original.email}
              </p>
            </div>
          ),
        }),
        createColumn<DepartmentMember>({
          accessorKey: "joined_at",
          labelKey: "departments.members.joined",
          cell: ({ row }) => date(row.original.joined_at, undefined, locale),
        }),
        ...(canWrite
          ? [
              createColumn<DepartmentMember>({
                id: "actions",
                labelKey: "common.actions",
                meta: { headerClassName: "text-right" },
                cell: ({ row }) => (
                  <div className="flex justify-end">
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="text-destructive"
                      onClick={() => setRemoving(row.original)}
                    >
                      <UserMinus className="size-4" />
                      {t("departments.members.remove")}
                    </Button>
                  </div>
                ),
              }),
            ]
          : []),
      ] as ColumnDef<DepartmentMember, unknown>[],
    [canWrite, locale, t],
  );

  return (
    <EntitySectionCard
      title={t("departments.members.title")}
      description={t("departments.members.description")}
      badge={query.data?.total}
    >
      <div className="space-y-4">
        {canPick ? (
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
            <AsyncCombobox
              value={picked}
              onValueChange={setPicked}
              loadOptions={searchMembers}
              placeholder={t("departments.members.add_placeholder")}
              searchPlaceholder={t("departments.members.add_search")}
              emptyText={t("departments.members.add_empty")}
              className="min-w-0 shrink sm:max-w-sm"
            />
            <Button
              type="button"
              size="sm"
              disabled={!picked || setMember.isPending}
              onClick={() =>
                setMember.mutate(
                  { userUuid: picked, member: true },
                  { onSuccess: () => setPicked("") },
                )
              }
            >
              <UserPlus className="size-4" />
              {t("departments.members.add")}
            </Button>
          </div>
        ) : null}
        <EntityTable
          columns={columns}
          data={query.data?.items ?? []}
          getRowId={(row) => row.uuid}
          isLoading={query.isLoading}
          isError={query.isError}
          errorDescription={t("departments.members.load_failed")}
          onRetry={() => void query.refetch()}
          emptyTitle={t("departments.members.empty_title")}
          emptyDescription={t("departments.members.empty_description")}
          total={query.data?.total ?? 0}
          state={listState.tableState}
          features={{
            // The endpoint only pages.
            globalFilter: false,
            columnFilters: false,
            sorting: false,
            columnVisibility: false,
            density: false,
            rowSelection: false,
            viewMode: false,
          }}
        />
      </div>
      <ConfirmDialog
        open={Boolean(removing)}
        title={t("departments.members.remove_title", {
          name: removing ? personName(removing) : "",
        })}
        description={t("departments.members.remove_description")}
        confirmLabel={t("departments.members.remove")}
        variant="destructive"
        isPending={setMember.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          setMember.mutate(
            { userUuid: removing.uuid, member: false },
            { onSettled: () => setRemoving(null) },
          );
        }}
      />
    </EntitySectionCard>
  );
}
