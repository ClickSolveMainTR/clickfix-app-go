"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useMemo } from "react";
import { FormProvider, useForm } from "react-hook-form";

import { ErrorState } from "@/components/common/error-state";
import { EntitySectionCard } from "@/components/entity";
import { AppInput, AppSwitch } from "@/components/forms";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  useAlertRules,
  useSetAlertRule,
} from "@/features/work/hooks/use-audit";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  type AlertRuleFormValues,
  createAlertRuleSchema,
} from "@/features/work/schemas/alert-rule-form";
import type { WorkAlertRule } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

function RuleForm({ rule }: { rule: WorkAlertRule }) {
  const { t } = useLocale();
  const save = useSetAlertRule();
  const schema = useMemo(() => createAlertRuleSchema(t), [t]);
  const form = useForm<AlertRuleFormValues>({
    resolver: zodResolver(schema),
    values: {
      enabled: rule.enabled,
      threshold: String(rule.threshold),
      window_minutes: String(rule.window_minutes),
    },
  });
  const submit = form.handleSubmit(async (values) => {
    try {
      await save.mutateAsync({
        rule: rule.rule,
        enabled: values.enabled,
        threshold: Number(values.threshold),
        window_minutes: Number(values.window_minutes),
      });
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["threshold", "window_minutes"],
        {},
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <form className="space-y-4" onSubmit={submit} noValidate>
        <AppSwitch name="enabled" label={t("work.audit.rules.enabled")} />
        <div className="grid gap-4 sm:grid-cols-2">
          <AppInput
            name="threshold"
            type="number"
            min={1}
            max={1000}
            label={t("work.audit.rules.threshold")}
            description={t("work.audit.rules.default", {
              value: rule.default_threshold ?? 0,
            })}
          />
          <AppInput
            name="window_minutes"
            type="number"
            min={1}
            max={1440}
            label={t("work.audit.rules.window_minutes")}
            description={t("work.audit.rules.default", {
              value: rule.default_window_minutes ?? 0,
            })}
          />
        </div>
        <div className="flex justify-end">
          <Button
            type="submit"
            size="sm"
            disabled={!form.formState.isDirty || form.formState.isSubmitting}
          >
            {t("work.audit.rules.save")}
          </Button>
        </div>
      </form>
    </FormProvider>
  );
}

/** "Kurallar" tab: when the audit log raises an alarm (TMS-86). */
export function AuditAlertRulesTab() {
  const { t } = useLocale();
  const query = useAlertRules();
  if (query.isError) {
    return (
      <ErrorState
        title={t("work.audit.rules.load_failed")}
        onRetry={() => void query.refetch()}
      />
    );
  }
  if (!query.data) return <Skeleton className="h-64 w-full" />;
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      {query.data.items.map((rule) => (
        <EntitySectionCard
          key={rule.rule}
          title={t(`work.audit.rules.${rule.rule}.title`)}
          description={t(`work.audit.rules.${rule.rule}.description`)}
          actions={
            rule.threshold === null ? (
              <Badge variant="secondary">
                {t("work.audit.rules.always_on")}
              </Badge>
            ) : null
          }
        >
          {rule.threshold === null ? null : <RuleForm rule={rule} />}
        </EntitySectionCard>
      ))}
    </div>
  );
}
