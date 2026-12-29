"use client";

import { zodResolver } from "@hookform/resolvers/zod";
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
import { useSaveMilestone } from "@/features/work/hooks/use-milestones";
import type { WorkMilestone } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Creates a milestone, or changes one (TMS-33). */
export function MilestoneDialog({
  project,
  milestone,
  onClose,
  onSaved,
}: {
  project: string;
  milestone?: WorkMilestone;
  onClose: () => void;
  onSaved: (uuid: string) => void;
}) {
  const { t } = useLocale();
  const save = useSaveMilestone();
  const schema = useMemo(
    () =>
      z.object({
        name: z
          .string()
          .trim()
          .min(1, t("work.milestones.validation.required"))
          .max(120),
        description: z.string().max(1000),
        due_date: z.string(),
      }),
    [t],
  );
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: milestone?.name ?? "",
      description: milestone?.description ?? "",
      due_date: milestone?.due_date ?? "",
    },
  });
  const submit = form.handleSubmit(async (values) => {
    try {
      const saved = await save.mutateAsync({
        project,
        milestone: milestone?.uuid,
        // An empty date means none.
        body: { ...values, due_date: values.due_date || "" },
      });
      onSaved(saved.uuid);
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
            {t(
              milestone
                ? "work.milestones.edit_title"
                : "work.milestones.add_title",
            )}
          </DialogTitle>
          <DialogDescription>
            {t("work.milestones.dialog_hint")}
          </DialogDescription>
        </DialogHeader>
        <FormProvider {...form}>
          <form className="space-y-4" onSubmit={submit} noValidate>
            <AppInput name="name" label={t("work.milestones.fields.name")} />
            <AppTextarea
              name="description"
              label={t("work.milestones.fields.description")}
              rows={3}
            />
            <AppDatePicker
              name="due_date"
              label={t("work.milestones.fields.due_date")}
            />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                {t("form.cancel")}
              </Button>
              <Button type="submit" disabled={form.formState.isSubmitting}>
                {t("work.milestones.actions.save")}
              </Button>
            </DialogFooter>
          </form>
        </FormProvider>
      </DialogContent>
    </Dialog>
  );
}
