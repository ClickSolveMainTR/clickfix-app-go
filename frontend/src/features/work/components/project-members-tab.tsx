"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { UserMinus, UserPlus } from "lucide-react";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { createColumn, DataTable } from "@/components/tables";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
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
import { PeriodField } from "@/features/work/components/period-field";
import {
  useProjectMembers,
  useRemoveProjectMember,
  useSetProjectMember,
} from "@/features/work/hooks/use-projects";
import { useSearchPeople } from "@/features/work/hooks/use-search-people";
import {
  emptyPeriod,
  periodProblem,
  periodToTemporary,
} from "@/features/work/lib/temporary";
import type {
  WorkProjectDetail,
  WorkProjectMember,
  WorkProjectRole,
} from "@/features/work/types";
import { date, datetime } from "@/lib/utils/format";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const ROLES: WorkProjectRole[] = ["viewer", "editor", "manager"];

function RoleSelect({
  value,
  roles,
  onChange,
  disabled,
  label,
}: {
  value: WorkProjectRole;
  roles: WorkProjectRole[];
  onChange: (role: WorkProjectRole) => void;
  disabled?: boolean;
  label: string;
}) {
  const { t } = useLocale();
  return (
    <Select
      value={value}
      onValueChange={(next) => onChange(next as WorkProjectRole)}
      disabled={disabled}
    >
      <SelectTrigger className="h-8 w-36" aria-label={label}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {roles.map((role) => (
          <SelectItem key={role} value={role}>
            {t(`work.projects.roles.${role}`)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** "Üyeler" tab: direct members of the project and their roles. */
export function ProjectMembersTab({
  project,
  canManage,
}: {
  project: WorkProjectDetail;
  canManage: boolean;
}) {
  const { t, locale } = useLocale();
  const { user } = useAuth();
  const { can } = usePermission();
  const router = useRouter();
  const query = useProjectMembers(project.uuid);
  const setMember = useSetProjectMember(project.uuid);
  const removeMember = useRemoveProjectMember(project.uuid);
  const [picked, setPicked] = useState("");
  const [role, setRole] = useState<WorkProjectRole>("viewer");
  const [period, setPeriod] = useState(() => emptyPeriod());
  const [removing, setRemoving] = useState<WorkProjectMember | null>(null);
  const members = useMemo(() => query.data ?? [], [query.data]);
  const memberIds = useMemo(() => members.map((m) => m.uuid), [members]);
  // Nobody gives, changes or takes away a role above their own (TMS-9).
  const roles = useMemo(
    () =>
      ROLES.filter(
        (value) =>
          value === "viewer" ||
          (value === "editor" ? project.can_edit : project.can_manage),
      ),
    [project.can_edit, project.can_manage],
  );
  const busy = setMember.isPending || removeMember.isPending;
  const removingSelf = removing?.uuid === user?.uuid;

  const searchPeople = useSearchPeople();

  const columns = useMemo(
    () =>
      [
        createColumn<WorkProjectMember>({
          id: "member",
          accessorFn: (row) => `${personName(row)} ${row.email}`,
          labelKey: "work.projects.members.member",
          gridPrimary: true,
          cell: ({ row }) => (
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">
                {personName(row.original)}
              </p>
              <p className="text-muted-foreground truncate text-xs font-normal">
                {row.original.email} ·{" "}
                {date(row.original.joined_at, undefined, locale)}
              </p>
              {row.original.expires_at ? (
                <p className="text-muted-foreground truncate text-xs font-normal">
                  {row.original.starts_at &&
                  new Date(row.original.starts_at) > new Date()
                    ? t("work.projects.members.from_until", {
                        from: datetime(
                          row.original.starts_at,
                          undefined,
                          locale,
                        ),
                        date: datetime(
                          row.original.expires_at,
                          undefined,
                          locale,
                        ),
                      })
                    : t("work.projects.members.until", {
                        date: datetime(
                          row.original.expires_at,
                          undefined,
                          locale,
                        ),
                      })}
                </p>
              ) : null}
            </div>
          ),
        }),
        createColumn<WorkProjectMember>({
          accessorKey: "role",
          labelKey: "work.projects.members.role",
          searchable: false,
          cell: ({ row }) =>
            canManage && roles.includes(row.original.role) ? (
              <RoleSelect
                roles={roles}
                value={row.original.role}
                disabled={busy}
                label={t("work.projects.members.role_of", {
                  name: personName(row.original),
                })}
                onChange={(next) =>
                  setMember.mutate({
                    user: row.original.uuid,
                    role: next,
                    // Without its window the membership would become permanent.
                    temporary: row.original.expires_at
                      ? {
                          starts_at: row.original.starts_at,
                          expires_at: row.original.expires_at,
                        }
                      : undefined,
                  })
                }
              />
            ) : (
              t(`work.projects.roles.${row.original.role}`)
            ),
        }),
        ...(canManage
          ? [
              createColumn<WorkProjectMember>({
                id: "actions",
                labelKey: "common.actions",
                enableSorting: false,
                meta: { headerClassName: "text-right" },
                cell: ({ row }) =>
                  roles.includes(row.original.role) ? (
                    <div className="flex justify-end">
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="text-destructive"
                        disabled={busy}
                        onClick={() => setRemoving(row.original)}
                      >
                        <UserMinus className="size-4" />
                        {t("work.projects.members.remove")}
                      </Button>
                    </div>
                  ) : null,
              }),
            ]
          : []),
      ] as ColumnDef<WorkProjectMember, unknown>[],
    [busy, canManage, locale, roles, setMember, t],
  );

  return (
    <EntitySectionCard
      title={t("work.projects.members.title")}
      description={t("work.projects.members.description")}
      badge={members.length}
    >
      <div className="space-y-4">
        {canManage && can(permissions.tenant.members.read) ? (
          <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-start">
            <AsyncCombobox
              value={picked}
              onValueChange={setPicked}
              loadOptions={searchPeople}
              selectedValues={memberIds}
              hideSelected
              placeholder={t("work.projects.members.add_placeholder")}
              searchPlaceholder={t("work.projects.members.add_search")}
              emptyText={t("work.projects.members.add_empty")}
              className="sm:max-w-sm"
            />
            <RoleSelect
              roles={roles}
              value={role}
              onChange={setRole}
              label={t("work.projects.members.role")}
            />
            <PeriodField value={period} onChange={setPeriod} />
            <Button
              type="button"
              className="h-9"
              size="sm"
              disabled={
                !picked ||
                busy ||
                !query.isSuccess ||
                Boolean(periodProblem(period))
              }
              onClick={() =>
                setMember.mutate(
                  { user: picked, role, temporary: periodToTemporary(period) },
                  { onSuccess: () => setPicked("") },
                )
              }
            >
              <UserPlus className="size-4" />
              {t("work.projects.members.add")}
            </Button>
          </div>
        ) : null}
        {query.isError ? (
          <ErrorState
            title={t("common.error_generic")}
            description={t("work.projects.members.load_failed")}
            onRetry={() => void query.refetch()}
            retryLabel={t("common.retry")}
          />
        ) : (
          <DataTable
            columns={columns}
            data={members}
            getRowId={(row) => row.uuid}
            isLoading={query.isLoading}
            emptyTitle={t("work.projects.members.empty")}
            initialState={{ pagination: { pageIndex: 0, pageSize: 20 } }}
            features={{
              columnFilters: false,
              columnVisibility: false,
              density: false,
              rowSelection: false,
              viewMode: false,
            }}
          />
        )}
      </div>
      <ConfirmDialog
        open={Boolean(removing)}
        title={t("work.projects.members.remove_title", {
          name: removing ? personName(removing) : "",
        })}
        description={
          removingSelf
            ? t("work.projects.members.remove_self")
            : t("work.projects.members.remove_description")
        }
        confirmLabel={t("work.projects.members.remove")}
        variant="destructive"
        isPending={removeMember.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          removeMember.mutate(removing.uuid, {
            onSuccess: () => {
              if (removingSelf) router.replace(routes.cms.work);
            },
            onSettled: () => setRemoving(null),
          });
        }}
      />
    </EntitySectionCard>
  );
}
