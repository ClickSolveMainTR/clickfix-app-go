"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { format } from "date-fns";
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
import { useSaveTimeEntry } from "@/features/work/hooks/use-time";
import { entryRange } from "@/features/work/lib/duration";
import type { WorkTimeEntry } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Time typed in by hand, or a correction of a finished entry (TMS-31). */
export function TimeEntryDialog({
  task,
  entry,
  onClose,
}: {
  task: string;
  entry?: WorkTimeEntry;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const save = useSaveTimeEntry();
  const schema = useMemo(() => {
    const required = z.string().min(1, t("work.time.validation.required"));
    return z.object({
      day: required,
      start: required,
      end: required,
      note: z.string().max(500, t("work.time.validation.note_too_long")),
    });
  }, [t]);
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      day: format(
        entry ? new Date(entry.started_at) : new Date(),
        "yyyy-MM-dd",
      ),
      start: entry ? format(new Date(entry.started_at), "HH:mm") : "",
      end: entry?.ended_at ? format(new Date(entry.ended_at), "HH:mm") : "",
      note: entry?.note ?? "",
    },
  });
  const submit = form.handleSubmit(async ({ day, start, end, note }) => {
    const range = entryRange(day, start, end);
    // Times the person did not touch keep their seconds.
    const dirty = form.formState.dirtyFields;
    if (entry?.ended_at && !dirty.day && !dirty.start && !dirty.end) {
      range.started_at = entry.started_at;
      range.ended_at = entry.ended_at;
    }
    try {
      await save.mutateAsync({ task, entry: entry?.uuid, ...range, note });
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
            {t(entry ? "work.time.edit_title" : "work.time.add_title")}
          </DialogTitle>
          <DialogDescription>{t("work.time.entry_hint")}</DialogDescription>
        </DialogHeader>
        <FormProvider {...form}>
          <form className="space-y-4" onSubmit={submit} noValidate>
            <AppDatePicker name="day" label={t("work.time.fields.day")} />
            <div className="grid grid-cols-2 gap-4">
              <AppInput
                name="start"
                type="time"
                label={t("work.time.fields.start")}
              />
              <AppInput
                name="end"
                type="time"
                label={t("work.time.fields.end")}
              />
            </div>
            <AppTextarea
              name="note"
              label={t("work.time.fields.note")}
              rows={3}
            />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                {t("form.cancel")}
              </Button>
              <Button type="submit" disabled={form.formState.isSubmitting}>
                {t("work.time.actions.save")}
              </Button>
            </DialogFooter>
          </form>
        </FormProvider>
      </DialogContent>
    </Dialog>
  );
}
