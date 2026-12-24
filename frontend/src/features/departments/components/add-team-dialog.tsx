"use client";

import { useMemo } from "react";
import type { z } from "zod";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { AppForm, AppInput, FormActions } from "@/components/forms";
import { Button } from "@/components/ui/button";
import { placeInput, type Place } from "@/features/departments/lib/tree";
import { ColorField } from "@/features/teams/components/team-form";
import { useCreateTeam } from "@/features/teams/hooks/use-teams";
import { createTeamSchema } from "@/features/teams/schemas/team-form";
import { useLocale } from "@/providers/locale-provider";

export type AddTeamTarget = {
  place: Place;
  /** Department or parent team; null without a department. */
  name: string | null;
};

type Values = Pick<
  z.infer<ReturnType<typeof createTeamSchema>>,
  "name" | "color"
>;

/** New team at a place of the department tree (name and color only). */
export function AddTeamDialog({
  target,
  onClose,
}: {
  target: AddTeamTarget | null;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const create = useCreateTeam();
  const schema = useMemo(
    () => createTeamSchema(t).pick({ name: true, color: true }),
    [t],
  );
  return (
    <AppDialog
      open={Boolean(target)}
      onOpenChange={(open) => !open && onClose()}
      title={
        target?.name
          ? t("departments.tree.add_title", { name: target.name })
          : t("departments.tree.add_title_none")
      }
      description={t("departments.tree.add_description")}
    >
      {target ? (
        <AppForm<Values>
          className="space-y-4"
          schema={schema}
          defaultValues={{ name: "", color: "" }}
          onSubmit={async (values) => {
            await create.mutateAsync({
              name: values.name.trim(),
              color: values.color.trim().toUpperCase(),
              ...placeInput(target.place),
            });
            onClose();
          }}
        >
          {(form) => (
            <>
              <AppInput name="name" label={t("teams.fields.name")} />
              <ColorField />
              <FormActions>
                <Button type="button" variant="outline" onClick={onClose}>
                  {t("form.cancel")}
                </Button>
                <Button type="submit" disabled={form.formState.isSubmitting}>
                  {t("teams.actions.create")}
                </Button>
              </FormActions>
            </>
          )}
        </AppForm>
      ) : null}
    </AppDialog>
  );
}
