"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { UserMinus, UserPlus } from "lucide-react";
import { useMemo, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { createColumn, DataTable } from "@/components/tables";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { permissions } from "@/config/permissions";
import { useDepartmentTree } from "@/features/departments/hooks/use-departments";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { PeriodField } from "@/features/work/components/period-field";
import {
  useCustomRoles,
  useGrantRole,
  useRevokeRole,
  useScopeRoles,
} from "@/features/work/hooks/use-access";
import { useSearchPeople } from "@/features/work/hooks/use-search-people";
import { roleName } from "@/features/work/lib/access-text";
import {
  emptyPeriod,
  periodProblem,
  periodToTemporary,
} from "@/features/work/lib/temporary";
import type { WorkRoleAssignment, WorkRoleScope } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const SYSTEM_ROLES = ["viewer", "editor", "manager"];
type SubjectType = WorkRoleAssignment["subject"]["type"];
type Tree = NonNullable<ReturnType<typeof useDepartmentTree>["data"]>;

/** The role as the API names it in a path. */
const roleKey = (row: WorkRoleAssignment) => row.custom_role?.uuid ?? row.role;

function GrantForm({
  scope,
  department,
  tree,
}: {
  scope: WorkRoleScope;
  /** Whose custom roles can be given here; empty for none. */
  department: string;
  tree: Tree;
}) {
  const { t } = useLocale();
  const { can } = usePermission();
  const grant = useGrantRole();
  const custom = useCustomRoles(department);
  const searchPeople = useSearchPeople();
  const mayPickPeople = can(permissions.tenant.members.read);
  const [type, setType] = useState<SubjectType>(
    mayPickPeople ? "user" : "team",
  );
  const [subject, setSubject] = useState("");
  const [role, setRole] = useState("viewer");
  const [period, setPeriod] = useState(() => emptyPeriod());
  const units = (type === "team" ? tree.teams : tree.departments).map(
    (unit) => ({ value: unit.uuid, label: unit.name }),
  );

  return (
    <div className="space-y-3">
      <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-start">
        <Select
          value={type}
          onValueChange={(next) => {
            setType(next as SubjectType);
            setSubject("");
          }}
        >
          <SelectTrigger
            className="h-9 sm:w-36"
            aria-label={t("work.access.roles.subject_type")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {(["user", "team", "department"] as const)
              .filter((value) => value !== "user" || mayPickPeople)
              .map((value) => (
                <SelectItem key={value} value={value}>
                  {t(`work.access.subjects.${value}`)}
                </SelectItem>
              ))}
          </SelectContent>
        </Select>
        <AsyncCombobox
          key={type}
          value={subject}
          onValueChange={setSubject}
          {...(type === "user"
            ? { loadOptions: searchPeople }
            : { options: units })}
          placeholder={t(`work.access.roles.pick.${type}`)}
          searchPlaceholder={t("work.access.roles.search")}
          emptyText={t("work.access.nobody_found")}
          className="sm:w-64"
        />
        <Select value={role} onValueChange={setRole}>
          <SelectTrigger
            className="h-9 sm:w-44"
            aria-label={t("work.projects.members.role")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SYSTEM_ROLES.map((value) => (
              <SelectItem key={value} value={value}>
                {t(`work.projects.roles.${value}`)}
              </SelectItem>
            ))}
            {(custom.data ?? []).map((item) => (
              <SelectItem key={item.uuid} value={item.uuid}>
                {item.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <PeriodField value={period} onChange={setPeriod} />
        <Button
          type="button"
          className="h-9"
          size="sm"
          disabled={
            !subject || grant.isPending || Boolean(periodProblem(period))
          }
          onClick={() =>
            grant.mutate(
              {
                ref: { scope, role, subject: { type, uuid: subject } },
                temporary: periodToTemporary(period),
              },
              { onSuccess: () => setSubject("") },
            )
          }
        >
          <UserPlus className="size-4" />
          {t("work.access.roles.grant")}
        </Button>
      </div>
      {type !== "user" ? (
        <p className="text-muted-foreground text-xs">
          {t("work.access.roles.members_hint")}
        </p>
      ) : null}
    </div>
  );
}

function ScopeRoles({
  scope,
  department,
  tree,
}: {
  scope: WorkRoleScope;
  department: string;
  tree: Tree;
}) {
  const { t, locale } = useLocale();
  const query = useScopeRoles(scope);
  const revoke = useRevokeRole();
  const [revoking, setRevoking] = useState<WorkRoleAssignment | null>(null);

  const columns = useMemo(
    () =>
      [
        createColumn<WorkRoleAssignment>({
          id: "subject",
          accessorFn: (row) => row.subject.name,
          labelKey: "work.access.roles.subject",
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">
                {original.subject.name}
              </p>
              <p className="text-muted-foreground text-xs font-normal">
                {original.subject.type === "user"
                  ? t("work.access.subjects.user")
                  : t(`work.access.members_of.${original.subject.type}`, {
                      count: original.subject.member_count,
                    })}
              </p>
            </div>
          ),
        }),
        createColumn<WorkRoleAssignment>({
          id: "role",
          accessorFn: (row) => roleName(t, row.role, row.custom_role),
          labelKey: "work.projects.members.role",
        }),
        createColumn<WorkRoleAssignment>({
          id: "period",
          accessorFn: (row) => row.expires_at ?? "",
          labelKey: "work.access.period.label",
          searchable: false,
          cell: ({ row: { original } }) => {
            if (!original.expires_at) return t("work.access.period.permanent");
            const until = datetime(original.expires_at, undefined, locale);
            return original.starts_at &&
              new Date(original.starts_at) > new Date()
              ? t("work.projects.members.from_until", {
                  from: datetime(original.starts_at, undefined, locale),
                  date: until,
                })
              : t("work.projects.members.until", { date: until });
          },
        }),
        createColumn<WorkRoleAssignment>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          cell: ({ row }) => (
            <div className="flex justify-end">
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="text-destructive"
                disabled={revoke.isPending}
                onClick={() => setRevoking(row.original)}
              >
                <UserMinus className="size-4" />
                {t("work.access.roles.revoke")}
              </Button>
            </div>
          ),
        }),
      ] as ColumnDef<WorkRoleAssignment, unknown>[],
    [locale, revoke.isPending, t],
  );

  if (query.isError) {
    const forbidden = isApiError(query.error) && query.error.isForbidden;
    return (
      <ErrorState
        title={t(forbidden ? "common.error_forbidden" : "common.error_generic")}
        description={t(
          forbidden
            ? "work.access.roles.scope_forbidden"
            : "work.access.roles.load_failed",
        )}
        onRetry={forbidden ? undefined : () => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }

  return (
    <EntitySectionCard
      title={t("work.access.roles.title")}
      description={t(`work.access.roles.reach.${scope.type}`)}
      badge={query.data?.length}
    >
      <div className="space-y-4">
        <GrantForm scope={scope} department={department} tree={tree} />
        <DataTable
          columns={columns}
          data={query.data ?? []}
          getRowId={(row) =>
            `${roleKey(row)}-${row.subject.type}-${row.subject.uuid}`
          }
          isLoading={query.isLoading}
          emptyTitle={t("work.access.roles.empty")}
          initialState={{ pagination: { pageIndex: 0, pageSize: 20 } }}
          features={{
            columnFilters: false,
            columnVisibility: false,
            density: false,
            rowSelection: false,
            viewMode: false,
          }}
        />
      </div>
      <ConfirmDialog
        open={Boolean(revoking)}
        title={t("work.access.roles.revoke_title", {
          name: revoking?.subject.name ?? "",
        })}
        description={t("work.access.roles.revoke_description")}
        confirmLabel={t("work.access.roles.revoke")}
        variant="destructive"
        isPending={revoke.isPending}
        onCancel={() => setRevoking(null)}
        onConfirm={() => {
          if (!revoking) return;
          revoke.mutate(
            { scope, role: roleKey(revoking), subject: revoking.subject },
            { onSettled: () => setRevoking(null) },
          );
        }}
      />
    </EntitySectionCard>
  );
}

/** "Rol atamaları" tab: roles given on the company, a department or a team. */
export function RoleAssignmentsTab() {
  const { t } = useLocale();
  const { active } = useActiveOrganization();
  const { can } = usePermission();
  const mayReadUnits = can(permissions.tenant.departments.read);
  const query = useDepartmentTree(mayReadUnits);
  const tree = query.data ?? { departments: [], teams: [] };
  const organization = active?.uuid ?? "";
  const options = [
    {
      value: `organization:${organization}`,
      label: t("work.access.roles.company"),
    },
    ...tree.departments.map((unit) => ({
      value: `department:${unit.uuid}`,
      label: unit.name,
      description: t("work.access.subjects.department"),
    })),
    ...tree.teams.map((unit) => ({
      value: `team:${unit.uuid}`,
      label: unit.name,
      description: t("work.access.subjects.team"),
    })),
  ];
  const [picked, setPicked] = useState("");
  const value = picked || options[0].value;
  const [type, uuid] = value.split(":");
  const scope = { type, uuid } as WorkRoleScope;
  const department =
    type === "department"
      ? uuid
      : (tree.teams.find((team) => type === "team" && team.uuid === uuid)
          ?.department_uuid ?? "");

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
        <Label htmlFor="work-role-scope">{t("work.access.roles.scope")}</Label>
        <AsyncCombobox
          id="work-role-scope"
          value={value}
          onValueChange={setPicked}
          options={options}
          searchPlaceholder={t("work.access.roles.search")}
          className="sm:max-w-sm"
        />
      </div>
      {query.isError ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.access.units_load_failed")}
          onRetry={() => void query.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : null}
      {mayReadUnits ? null : (
        <p className="text-muted-foreground text-sm">
          {t("work.access.units_unreadable")}
        </p>
      )}
      {/* The key drops a half-filled form when the scope changes. */}
      <ScopeRoles
        key={value}
        scope={scope}
        department={department}
        tree={tree}
      />
    </div>
  );
}
