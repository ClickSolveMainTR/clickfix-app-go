"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { FormProvider, useForm, useWatch } from "react-hook-form";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntityRowActions, EntitySectionCard } from "@/components/entity";
import { AppInput, AppTextarea } from "@/components/forms";
import { createColumn, DataTable } from "@/components/tables";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { useDepartmentOptions } from "@/features/departments";
import {
  useCustomRoleMeta,
  useCustomRoles,
  useDeleteCustomRole,
  useSaveCustomRole,
} from "@/features/work/hooks/use-access";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  createCustomRoleSchema,
  type CustomRoleFormValues,
} from "@/features/work/schemas/access-form";
import type { WorkCustomRole, WorkCustomRoleMeta } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

function RoleForm({
  department,
  role,
  permissions,
  onClose,
}: {
  department: string;
  role?: WorkCustomRole;
  permissions: WorkCustomRoleMeta["permissions"];
  onClose: () => void;
}) {
  const { t } = useLocale();
  const save = useSaveCustomRole(department);
  const schema = useMemo(() => createCustomRoleSchema(t), [t]);
  const form = useForm<CustomRoleFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: role?.name ?? "",
      description: role?.description ?? "",
      permissions: role?.permissions ?? ["view"],
    },
  });
  const selected = useWatch({ control: form.control, name: "permissions" });
  const submit = form.handleSubmit(async (values) => {
    try {
      await save.mutateAsync({ uuid: role?.uuid, body: values });
      onClose();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["name", "description"],
        { name: t("work.access.custom.name_taken") },
        t("common.error_generic"),
      );
    }
  });

  return (
    <FormProvider {...form}>
      <form className="space-y-4" onSubmit={submit} noValidate>
        <AppInput
          name="name"
          label={t("work.access.custom.name")}
          maxLength={100}
          autoComplete="off"
          autoFocus
        />
        <AppTextarea
          name="description"
          label={t("work.access.custom.description")}
          rows={2}
        />
        <fieldset className="space-y-3">
          <legend className="mb-2 text-sm font-medium">
            {t("work.access.custom.permissions")}
          </legend>
          {permissions.map(({ key, allowed }) => {
            const id = `work-role-${key}`;
            const checked = key === "view" || selected.includes(key);
            return (
              <div key={key} className="flex items-start gap-3">
                <Checkbox
                  id={id}
                  checked={checked}
                  // Every role can view; nobody gives what they do not have.
                  disabled={key === "view" || (!allowed && !checked)}
                  onCheckedChange={(next) =>
                    form.setValue(
                      "permissions",
                      next
                        ? [...selected, key]
                        : selected.filter((value) => value !== key),
                      { shouldDirty: true },
                    )
                  }
                />
                <div className="space-y-0.5">
                  <Label htmlFor={id}>
                    {t(`work.access.permissions.${key}`)}
                  </Label>
                  <p className="text-muted-foreground text-xs">
                    {allowed
                      ? t(`work.access.permission_hints.${key}`)
                      : t("work.access.custom.not_allowed")}
                  </p>
                </div>
              </div>
            );
          })}
        </fieldset>
        {role?.assignment_count ? (
          <p className="text-muted-foreground text-xs">
            {t("work.access.custom.in_use", { count: role.assignment_count })}
          </p>
        ) : null}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button type="submit" disabled={form.formState.isSubmitting}>
            {t("work.access.custom.save")}
          </Button>
        </DialogFooter>
      </form>
    </FormProvider>
  );
}

function DepartmentRoles({ department }: { department: string }) {
  const { t } = useLocale();
  const query = useCustomRoles(department);
  const meta = useCustomRoleMeta(department);
  const remove = useDeleteCustomRole();
  const [editing, setEditing] = useState<WorkCustomRole | "new" | null>(null);
  const [removing, setRemoving] = useState<WorkCustomRole | null>(null);
  const permissions = meta.data?.permissions ?? [];
  // Creating needs lasting rights; then at least "view" is allowed.
  const mayCreate = permissions.some((item) => item.allowed);

  const columns = useMemo(
    () =>
      [
        createColumn<WorkCustomRole>({
          accessorKey: "name",
          labelKey: "work.access.custom.name",
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">{original.name}</p>
              {original.description ? (
                <p className="text-muted-foreground line-clamp-2 text-xs font-normal whitespace-normal">
                  {original.description}
                </p>
              ) : null}
            </div>
          ),
        }),
        createColumn<WorkCustomRole>({
          id: "permissions",
          accessorFn: (row) => row.permissions.length,
          labelKey: "work.access.custom.permissions",
          searchable: false,
          cell: ({ row }) => (
            <div className="flex flex-wrap gap-1">
              {row.original.permissions.map((key) => (
                <Badge key={key} variant="secondary">
                  {t(`work.access.permissions.${key}`)}
                </Badge>
              ))}
            </div>
          ),
        }),
        createColumn<WorkCustomRole>({
          accessorKey: "assignment_count",
          labelKey: "work.access.custom.assignments",
          searchable: false,
        }),
        createColumn<WorkCustomRole>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          cell: ({ row: { original } }) => (
            <EntityRowActions
              actions={[
                {
                  id: "edit",
                  label: t("work.access.custom.edit"),
                  icon: Pencil,
                  onSelect: () => setEditing(original),
                },
                {
                  id: "delete",
                  label: t("work.access.custom.delete"),
                  icon: Trash2,
                  variant: "destructive",
                  disabled: original.assignment_count > 0,
                  disabledReason:
                    original.assignment_count > 0
                      ? t("work.access.custom.delete_blocked")
                      : undefined,
                  onSelect: () => setRemoving(original),
                },
              ]}
            />
          ),
        }),
      ] as ColumnDef<WorkCustomRole, unknown>[],
    [t],
  );

  const error = query.error ?? meta.error;
  if (error) {
    const forbidden = isApiError(error) && error.isForbidden;
    return (
      <ErrorState
        title={t(forbidden ? "common.error_forbidden" : "common.error_generic")}
        description={t(
          forbidden
            ? "work.access.roles.scope_forbidden"
            : "work.access.roles.load_failed",
        )}
        onRetry={
          forbidden
            ? undefined
            : () => {
                void query.refetch();
                void meta.refetch();
              }
        }
        retryLabel={t("common.retry")}
      />
    );
  }

  return (
    <EntitySectionCard
      title={t("work.access.custom.title")}
      description={t("work.access.custom.hint")}
      badge={query.data?.length}
      actions={
        mayCreate ? (
          <Button type="button" size="sm" onClick={() => setEditing("new")}>
            <Plus className="size-4" />
            {t("work.access.custom.create")}
          </Button>
        ) : null
      }
    >
      <DataTable
        columns={columns}
        data={query.data ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading || meta.isLoading}
        emptyTitle={t("work.access.custom.empty")}
        initialState={{ pagination: { pageIndex: 0, pageSize: 20 } }}
        features={{
          columnFilters: false,
          columnVisibility: false,
          density: false,
          rowSelection: false,
          viewMode: false,
        }}
      />
      <Dialog
        open={Boolean(editing)}
        onOpenChange={(open) => (open ? undefined : setEditing(null))}
      >
        <DialogContent className="max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {t(
                editing === "new"
                  ? "work.access.custom.create"
                  : "work.access.custom.edit",
              )}
            </DialogTitle>
            <DialogDescription>
              {t("work.access.custom.form_description")}
            </DialogDescription>
          </DialogHeader>
          {editing ? (
            <RoleForm
              department={department}
              role={editing === "new" ? undefined : editing}
              permissions={permissions}
              onClose={() => setEditing(null)}
            />
          ) : null}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={Boolean(removing)}
        title={t("work.access.custom.delete_title", {
          name: removing?.name ?? "",
        })}
        description={t("work.access.custom.delete_description")}
        confirmLabel={t("work.access.custom.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          remove.mutate(removing.uuid, { onSettled: () => setRemoving(null) });
        }}
      />
    </EntitySectionCard>
  );
}

/** "Özel roller" tab: the custom roles of a department (TMS-9). */
export function CustomRolesTab() {
  const { t } = useLocale();
  const departments = useDepartmentOptions();
  const [picked, setPicked] = useState("");
  const department = picked || (departments.options[0]?.value ?? "");

  if (!department) {
    if (departments.isLoading) return <Skeleton className="h-40" />;
    if (departments.isError) {
      return (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.access.units_load_failed")}
          onRetry={() => void departments.refetch()}
          retryLabel={t("common.retry")}
        />
      );
    }
    return (
      <p className="text-muted-foreground text-sm">
        {t("work.access.custom.no_departments")}
      </p>
    );
  }
  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
        <Label htmlFor="work-role-department">
          {t("work.access.subjects.department")}
        </Label>
        <Select value={department} onValueChange={setPicked}>
          <SelectTrigger id="work-role-department" className="sm:w-64">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {departments.options.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <DepartmentRoles key={department} department={department} />
    </div>
  );
}
