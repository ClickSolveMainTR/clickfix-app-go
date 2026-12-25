"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { addDays, format } from "date-fns";
import { useMemo } from "react";
import { FormProvider, useForm } from "react-hook-form";
import { z } from "zod";

import { AppDatePicker, AppInput, AppTextarea } from "@/components/forms";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useSaveSprint } from "@/features/work/hooks/use-sprints";
import type { WorkSprint } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Creates a sprint, or changes one that is not closed (TMS-32). */
export function SprintDialog({
  project,
  sprint,
  onClose,
}: {
  project: string;
  sprint?: WorkSprint;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const save = useSaveSprint();
  const schema = useMemo(() => {
    const required = t("work.sprints.validation.required");
    return z
      .object({
        name: z.string().trim().min(1, required).max(120),
        goal: z.string().max(1000),
        start_date: z.string().min(1, required),
        end_date: z.string().min(1, required),
      })
      .refine((v) => v.end_date >= v.start_date, {
        path: ["end_date"],
        message: t("work.sprints.validation.end_before_start"),
      });
  }, [t]);
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    // Two weeks, the usual length.
    defaultValues: {
      name: sprint?.name ?? "",
      goal: sprint?.goal ?? "",
      start_date: sprint?.start_date ?? format(new Date(), "yyyy-MM-dd"),
      end_date:
        sprint?.end_date ?? format(addDays(new Date(), 13), "yyyy-MM-dd"),
    },
  });
  const submit = form.handleSubmit(async (body) => {
    try {
      await save.mutateAsync({ project, sprint: sprint?.uuid, body });
      onClose();
    } catch (error) {
      appToast.error(
        error instanceof Error ? error.message : t("common.error_generic"),
      );
    }
  });

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {t(sprint ? "work.sprints.edit_title" : "work.sprints.add_title")}
          </DialogTitle>
          <DialogDescription>{t("work.sprints.dialog_hint")}</DialogDescription>
        </DialogHeader>
        <FormProvider {...form}>
          <form className="space-y-4" onSubmit={submit} noValidate>
            <AppInput name="name" label={t("work.sprints.fields.name")} />
            <AppTextarea
              name="goal"
              label={t("work.sprints.fields.goal")}
              rows={3}
            />
            <div className="grid gap-4 sm:grid-cols-2">
              <AppDatePicker
                name="start_date"
                label={t("work.sprints.fields.start_date")}
              />
              <AppDatePicker
                name="end_date"
                label={t("work.sprints.fields.end_date")}
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                {t("form.cancel")}
              </Button>
              <Button type="submit" disabled={form.formState.isSubmitting}>
                {t("work.sprints.actions.save")}
              </Button>
            </DialogFooter>
          </form>
        </FormProvider>
      </DialogContent>
    </Dialog>
  );
}
