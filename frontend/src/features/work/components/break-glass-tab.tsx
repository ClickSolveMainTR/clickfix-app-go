"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import type { ColumnDef } from "@tanstack/react-table";
import { ShieldAlert } from "lucide-react";
import { useMemo, useState } from "react";
import { FormProvider, useForm } from "react-hook-form";

import {
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { AppSelect, AppTextarea } from "@/components/forms";
import { createColumn } from "@/components/tables";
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
import { permissions } from "@/config/permissions";
import { EndBreakGlassDialog } from "@/features/work/components/break-glass-banner";
import {
  useBreakGlassList,
  useOpenBreakGlass,
  useStartBreakGlass,
} from "@/features/work/hooks/use-access";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  BREAK_GLASS_MINUTES,
  type BreakGlassFormValues,
  createBreakGlassSchema,
} from "@/features/work/schemas/access-form";
import type { WorkBreakGlass } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const STATUS_VARIANT = {
  active: "warning",
  expired: "outline",
  revoked: "secondary",
} as const;

const fullName = (person: { name: string; surname: string }) =>
  `${person.name} ${person.surname}`.trim();

function OpenForm({ onClose }: { onClose: () => void }) {
  const { t } = useLocale();
  const start = useStartBreakGlass();
  const schema = useMemo(() => createBreakGlassSchema(t), [t]);
  const form = useForm<BreakGlassFormValues>({
    resolver: zodResolver(schema),
    defaultValues: { reason: "", duration_minutes: "60" },
  });
  const submit = form.handleSubmit(async (values) => {
    try {
      await start.mutateAsync({
        reason: values.reason,
        duration_minutes: Number(values.duration_minutes),
      });
      onClose();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["reason", "duration_minutes"],
        {},
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <form className="space-y-4" onSubmit={submit} noValidate>
        <AppTextarea
          name="reason"
          label={t("work.access.break_glass.reason")}
          description={t("work.access.break_glass.reason_hint")}
          rows={3}
        />
        <AppSelect
          name="duration_minutes"
          label={t("work.access.break_glass.duration")}
          options={BREAK_GLASS_MINUTES.map((value) => ({
            value,
            label: t("work.access.break_glass.minutes", { count: value }),
          }))}
        />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button type="submit" disabled={form.formState.isSubmitting}>
            {t("work.access.break_glass.open")}
          </Button>
        </DialogFooter>
      </form>
    </FormProvider>
  );
}

/** "Acil durum" tab: opens break-glass access and shows its history (TMS-13). */
export function BreakGlassTab() {
  const { t, locale } = useLocale();
  const { can } = usePermission();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const query = useBreakGlassList({ limit, offset });
  const mine = useOpenBreakGlass();
  const [opening, setOpening] = useState(false);
  const [closing, setClosing] = useState("");

  const columns = useMemo(
    () =>
      [
        createColumn<WorkBreakGlass>({
          id: "user",
          accessorFn: (row) => fullName(row.user),
          labelKey: "work.access.break_glass.person",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              <p className="text-sm font-medium">{fullName(original.user)}</p>
              <p className="text-muted-foreground text-xs font-normal break-words whitespace-normal">
                {original.reason}
              </p>
            </div>
          ),
        }),
        createColumn<WorkBreakGlass>({
          accessorKey: "status",
          labelKey: "work.access.break_glass.status",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <div className="space-y-1">
              <Badge variant={STATUS_VARIANT[original.status]}>
                {t(`work.access.break_glass.statuses.${original.status}`)}
              </Badge>
              {original.revoked_by ? (
                <p className="text-muted-foreground text-xs">
                  {t("work.access.break_glass.closed_by", {
                    name: fullName(original.revoked_by),
                  })}
                </p>
              ) : null}
            </div>
          ),
        }),
        createColumn<WorkBreakGlass>({
          accessorKey: "starts_at",
          labelKey: "work.access.break_glass.time",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            `${datetime(original.starts_at, undefined, locale)} – ${datetime(
              original.revoked_at ?? original.expires_at,
              undefined,
              locale,
            )}`,
        }),
        createColumn<WorkBreakGlass>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          // The API lists other people's access to admins only, who may end it.
          cell: ({ row: { original } }) =>
            original.status === "active" ? (
              <div className="flex justify-end">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => setClosing(original.uuid)}
                >
                  {t("work.access.break_glass.close")}
                </Button>
              </div>
            ) : null,
        }),
      ] as ColumnDef<WorkBreakGlass, unknown>[],
    [locale, t],
  );

  return (
    <EntitySectionCard
      title={t("work.access.break_glass.title")}
      description={t("work.access.break_glass.description")}
      actions={
        can(permissions.tenant.work.breakGlass) ? (
          <Button
            type="button"
            size="sm"
            variant="destructive"
            disabled={!query.isSuccess || Boolean(mine)}
            onClick={() => setOpening(true)}
          >
            <ShieldAlert className="size-4" />
            {t("work.access.break_glass.open")}
          </Button>
        ) : null
      }
    >
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.access.break_glass.load_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t("work.access.break_glass.empty")}
        emptyDescription=""
        total={query.data?.total ?? 0}
        state={listState.tableState}
        features={{
          globalFilter: false,
          viewMode: false,
          columnFilters: false,
          rowSelection: false,
        }}
      />
      <Dialog open={opening} onOpenChange={setOpening}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("work.access.break_glass.open_title")}</DialogTitle>
            <DialogDescription>
              {t("work.access.break_glass.open_description")}
            </DialogDescription>
          </DialogHeader>
          {opening ? <OpenForm onClose={() => setOpening(false)} /> : null}
        </DialogContent>
      </Dialog>
      <EndBreakGlassDialog uuid={closing} onClose={() => setClosing("")} />
    </EntitySectionCard>
  );
}
