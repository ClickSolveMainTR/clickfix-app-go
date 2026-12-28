"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { Send, Trash2, UserPlus } from "lucide-react";
import { useMemo, useState } from "react";
import { FormProvider, useForm } from "react-hook-form";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { AppInput, AppSelect } from "@/components/forms";
import { createColumn, DataTable } from "@/components/tables";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { routes } from "@/config/routes";
import { CopyField } from "@/features/channels/components/setup-fields";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  useInviteCustomer,
  useProjectCustomers,
  useRemoveCustomer,
  useResendCustomerInvitation,
} from "@/features/work/hooks/use-projects";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  createCustomerSchema,
  CUSTOMER_ROLES,
  type CustomerFormValues,
} from "@/features/work/schemas/customer-form";
import type {
  WorkProjectCustomer,
  WorkProjectDetail,
} from "@/features/work/types";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

const STATUS_VARIANT = {
  pending: "warning",
  expired: "danger",
  active: "success",
  disabled: "outline",
} as const;

const isInvitation = (customer: WorkProjectCustomer) => !customer.accepted_at;

function InviteForm({
  project,
  onClose,
}: {
  project: string;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const invite = useInviteCustomer(project);
  const schema = useMemo(() => createCustomerSchema(t), [t]);
  const form = useForm<CustomerFormValues>({
    resolver: zodResolver(schema),
    defaultValues: { email: "", role: "own" },
  });
  const submit = form.handleSubmit(async (values) => {
    try {
      await invite.mutateAsync(values);
      onClose();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["email", "role"],
        { email: t("work.projects.validation.customer_taken") },
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <form className="space-y-4" onSubmit={submit} noValidate>
        <AppInput
          name="email"
          type="email"
          label={t("work.projects.customers.email")}
          autoComplete="off"
          maxLength={254}
          autoFocus
        />
        <AppSelect
          name="role"
          label={t("work.projects.customers.role")}
          description={t("work.projects.customers.role_hint")}
          options={CUSTOMER_ROLES.map((value) => ({
            value,
            label: t(`work.projects.customers.roles.${value}`),
          }))}
        />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button type="submit" disabled={form.formState.isSubmitting}>
            {t("work.projects.customers.send")}
          </Button>
        </DialogFooter>
      </form>
    </FormProvider>
  );
}

/** "Müşteriler" tab: customers of the project and open invitations (TMS-45). */
export function ProjectCustomersTab({
  project,
  canManage,
}: {
  project: WorkProjectDetail;
  canManage: boolean;
}) {
  const { active } = useActiveOrganization();
  const { t, locale } = useLocale();
  const query = useProjectCustomers(project.uuid);
  const resend = useResendCustomerInvitation(project.uuid);
  const remove = useRemoveCustomer(project.uuid);
  const [inviting, setInviting] = useState(false);
  const [removing, setRemoving] = useState<WorkProjectCustomer | null>(null);
  const customers = useMemo(() => query.data ?? [], [query.data]);
  const busy = resend.isPending || remove.isPending;
  const withdrawing = removing ? isInvitation(removing) : false;

  const columns = useMemo(
    () =>
      [
        createColumn<WorkProjectCustomer>({
          id: "customer",
          accessorFn: (row) => `${row.name} ${row.email}`,
          labelKey: "work.projects.customers.customer",
          gridPrimary: true,
          cell: ({ row }) => (
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">
                {row.original.name || row.original.email}
              </p>
              {row.original.name ? (
                <p className="text-muted-foreground truncate text-xs font-normal">
                  {row.original.email}
                </p>
              ) : null}
            </div>
          ),
        }),
        createColumn<WorkProjectCustomer>({
          accessorKey: "role",
          labelKey: "work.projects.customers.role",
          searchable: false,
          cell: ({ row }) =>
            t(`work.projects.customers.roles.${row.original.role}`),
        }),
        createColumn<WorkProjectCustomer>({
          accessorKey: "status",
          labelKey: "work.projects.customers.status",
          searchable: false,
          cell: ({ row: { original } }) => (
            <div className="space-y-1">
              <Badge variant={STATUS_VARIANT[original.status]}>
                {t(`work.projects.customers.statuses.${original.status}`)}
              </Badge>
              {original.status === "pending" ? (
                <p className="text-muted-foreground text-xs">
                  {t("work.projects.customers.valid_until", {
                    date: date(original.expires_at, undefined, locale),
                  })}
                </p>
              ) : null}
            </div>
          ),
        }),
        ...(canManage
          ? [
              createColumn<WorkProjectCustomer>({
                id: "actions",
                labelKey: "common.actions",
                enableSorting: false,
                meta: { headerClassName: "text-right" },
                cell: ({ row: { original } }) => (
                  <div className="flex justify-end gap-1">
                    {isInvitation(original) ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        disabled={busy}
                        onClick={() => resend.mutate(original.uuid)}
                      >
                        <Send className="size-4" />
                        {t("work.projects.customers.resend")}
                      </Button>
                    ) : null}
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="text-destructive"
                      disabled={busy}
                      onClick={() => setRemoving(original)}
                    >
                      <Trash2 className="size-4" />
                      {isInvitation(original)
                        ? t("work.projects.customers.withdraw")
                        : t("work.projects.customers.remove")}
                    </Button>
                  </div>
                ),
              }),
            ]
          : []),
      ] as ColumnDef<WorkProjectCustomer, unknown>[],
    [busy, canManage, locale, resend, t],
  );

  return (
    <EntitySectionCard
      title={t("work.projects.customers.title")}
      description={t("work.projects.customers.description")}
      badge={customers.length}
      actions={
        canManage ? (
          <Button type="button" size="sm" onClick={() => setInviting(true)}>
            <UserPlus className="size-4" />
            {t("work.projects.customers.invite")}
          </Button>
        ) : null
      }
    >
      {query.isError ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.projects.customers.load_failed")}
          onRetry={() => void query.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : (
        <DataTable
          columns={columns}
          data={customers}
          getRowId={(row) => row.uuid}
          isLoading={query.isLoading}
          emptyTitle={t("work.projects.customers.empty")}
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
      {active ? (
        <div className="mt-4 max-w-xl">
          <CopyField
            id="portal-address"
            label={t("work.portal.address")}
            value={`${window.location.origin}${routes.portal.home(active.slug)}`}
            hint={t("work.portal.address_hint")}
          />
        </div>
      ) : null}

      <Dialog open={inviting} onOpenChange={setInviting}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("work.projects.customers.invite")}</DialogTitle>
            <DialogDescription>
              {t("work.projects.customers.invite_description")}
            </DialogDescription>
          </DialogHeader>
          {inviting ? (
            <InviteForm
              project={project.uuid}
              onClose={() => setInviting(false)}
            />
          ) : null}
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(removing)}
        title={t(
          withdrawing
            ? "work.projects.customers.withdraw_title"
            : "work.projects.customers.remove_title",
          { name: removing?.name || removing?.email || "" },
        )}
        description={t(
          withdrawing
            ? "work.projects.customers.withdraw_description"
            : "work.projects.customers.remove_description",
        )}
        confirmLabel={t(
          withdrawing
            ? "work.projects.customers.withdraw"
            : "work.projects.customers.remove",
        )}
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
