"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useMemo, useState } from "react";
import { FormProvider, useForm } from "react-hook-form";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { AppInput } from "@/components/forms";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { RetentionCounts } from "@/features/work/components/retention-counts";
import { RetentionReportsCard } from "@/features/work/components/retention-reports-card";
import {
  useRetention,
  useSaveRetention,
} from "@/features/work/hooks/use-privacy";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  createRetentionSchema,
  RETENTION_PERIODS,
  retentionFormValues,
  type RetentionFormValues,
  retentionPeriods,
} from "@/features/work/schemas/retention-form";
import type { WorkRetention } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** How long data is kept, the next destruction run and its reports (TMS-83). */
export function PrivacyRetentionTab() {
  const { t, locale } = useLocale();
  const query = useRetention();
  if (query.isLoading) return <Skeleton className="h-80" />;
  if (query.isError || !query.data) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.privacy.retention.load_failed")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  const { next_run_at: next, due } = query.data;

  return (
    <div className="space-y-4">
      <Alert>
        <AlertDescription>{t("work.privacy.retention.draft")}</AlertDescription>
      </Alert>
      <PeriodsCard retention={query.data} />
      <EntitySectionCard
        title={t("work.privacy.retention.next_title")}
        description={
          next
            ? t("work.privacy.retention.next", {
                date: datetime(next, undefined, locale),
              })
            : t("work.privacy.retention.off")
        }
      >
        {next ? <RetentionCounts counts={due} /> : null}
      </EntitySectionCard>
      <RetentionReportsCard />
    </div>
  );
}

function PeriodsCard({ retention }: { retention: WorkRetention }) {
  const { t } = useLocale();
  const save = useSaveRetention();
  const [confirming, setConfirming] = useState<RetentionFormValues | null>(
    null,
  );
  const schema = useMemo(() => createRetentionSchema(t), [t]);
  const values = useMemo(
    () => retentionFormValues(retention.periods),
    [retention.periods],
  );
  const form = useForm<RetentionFormValues>({
    resolver: zodResolver(schema),
    values,
  });
  const store = async (next: RetentionFormValues) => {
    try {
      await save.mutateAsync(retentionPeriods(next));
    } catch (error) {
      showFormError(
        error,
        form.setError,
        RETENTION_PERIODS.map(({ name }) => name),
        {},
        t("common.error_generic"),
      );
    }
  };
  const submit = form.handleSubmit((next) => {
    // Keeping data longer destroys nothing, so it needs no warning.
    const sooner = RETENTION_PERIODS.some(({ name }) => {
      const days = Number(next[name]);
      return days > 0 && (!values[name] || days < Number(values[name]));
    });
    if (sooner) setConfirming(next);
    else void store(next);
  });

  return (
    <EntitySectionCard
      title={t("work.privacy.retention.title")}
      description={t("work.privacy.retention.description")}
    >
      <FormProvider {...form}>
        <form
          className="space-y-4"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <div className="grid gap-4 md:grid-cols-2">
            {RETENTION_PERIODS.map(({ name, suggested }) => (
              <AppInput
                key={name}
                name={name}
                inputMode="numeric"
                label={t(`work.privacy.retention.periods.${name}`)}
                placeholder={t("work.privacy.retention.forever")}
                description={`${t(`work.privacy.retention.hints.${name}`)} ${t("work.privacy.retention.suggested", { days: suggested })}`}
              />
            ))}
          </div>
          <Button
            type="submit"
            disabled={save.isPending || !form.formState.isDirty}
          >
            {t("work.privacy.retention.save")}
          </Button>
        </form>
      </FormProvider>
      <ConfirmDialog
        open={confirming !== null}
        variant="destructive"
        title={t("work.privacy.retention.confirm_title")}
        description={t("work.privacy.retention.confirm_description")}
        confirmLabel={t("work.privacy.retention.confirm")}
        onCancel={() => setConfirming(null)}
        onConfirm={() => {
          // Closed first: the step-up opens a dialog of its own.
          const next = confirming;
          setConfirming(null);
          if (next) void store(next);
        }}
      />
    </EntitySectionCard>
  );
}
