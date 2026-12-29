"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useMemo, useState } from "react";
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
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useDepartmentOptions } from "@/features/departments";
import { useSaveGoal } from "@/features/work/hooks/use-goals";
import { useProjectsList } from "@/features/work/hooks/use-projects";
import type { WorkGoal } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

type Scope = WorkGoal["scope"];

/** The scopes a goal below `parent` may have: as wide as it or narrower. */
function scopesBelow(parent: WorkGoal | undefined, organization: boolean) {
  if (parent?.scope === "project") return ["project"] as Scope[];
  if (parent?.scope === "department") {
    return ["department", "project"] as Scope[];
  }
  return (
    organization || parent
      ? ["organization", "department", "project"]
      : ["department", "project"]
  ) as Scope[];
}

/** Creates a goal (below `parent`), or changes `goal` (TMS-34). */
export function GoalDialog({
  goal,
  parent,
  canCreateOrganization,
  onClose,
  onSaved,
}: {
  goal?: WorkGoal;
  parent?: WorkGoal;
  canCreateOrganization: boolean;
  onClose: () => void;
  onSaved: (uuid: string) => void;
}) {
  const { t } = useLocale();
  const save = useSaveGoal();
  const scopes = scopesBelow(parent, canCreateOrganization);
  const [scope, setScope] = useState<Scope>(parent?.scope ?? scopes[0]);
  const [department, setDepartment] = useState(parent?.department?.uuid ?? "");
  const [project, setProject] = useState(parent?.project?.uuid ?? "");
  const departments = useDepartmentOptions().options;
  const projects = useProjectsList({ limit: 100, offset: 0 }).data?.items ?? [];

  const schema = useMemo(
    () =>
      z.object({
        name: z
          .string()
          .trim()
          .min(1, t("work.goals.validation.required"))
          .max(120),
        description: z.string().max(1000),
        due_date: z.string(),
      }),
    [t],
  );
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: goal?.name ?? "",
      description: goal?.description ?? "",
      due_date: goal?.due_date ?? "",
    },
  });
  const missing =
    !goal &&
    ((scope === "department" && !department) ||
      (scope === "project" && !project));
  const submit = form.handleSubmit(async (values) => {
    try {
      const fields = { ...values, due_date: values.due_date || "" };
      const saved = await save.mutateAsync({
        goal: goal?.uuid,
        body: goal
          ? fields
          : {
              ...fields,
              scope,
              department_uuid: scope === "department" ? department : undefined,
              project_uuid: scope === "project" ? project : undefined,
              parent_uuid: parent?.uuid,
            },
      });
      onSaved(saved.uuid);
      onClose();
    } catch (error) {
      appToast.error(
        error instanceof Error ? error.message : t("common.error_generic"),
      );
    }
  });

  const picker = (
    label: string,
    value: string,
    onChange: (value: string) => void,
    options: { value: string; label: string }[],
  ) => (
    <div className="space-y-2">
      <Label>{label}</Label>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger className="w-full" aria-label={label}>
          <SelectValue placeholder={label} />
        </SelectTrigger>
        <SelectContent>
          {options.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );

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
            {t(goal ? "work.goals.edit_title" : "work.goals.add_title")}
          </DialogTitle>
          <DialogDescription>
            {parent
              ? t("work.goals.below_hint", { name: parent.name })
              : t("work.goals.dialog_hint")}
          </DialogDescription>
        </DialogHeader>
        <FormProvider {...form}>
          <form className="space-y-4" onSubmit={submit} noValidate>
            <AppInput name="name" label={t("work.goals.fields.name")} />
            <AppTextarea
              name="description"
              label={t("work.goals.fields.description")}
              rows={3}
            />
            <AppDatePicker
              name="due_date"
              label={t("work.goals.fields.due_date")}
            />
            {goal ? null : (
              <>
                {picker(
                  t("work.goals.fields.scope"),
                  scope,
                  (value) => setScope(value as Scope),
                  scopes.map((value) => ({
                    value,
                    label: t(`work.goals.scope.${value}`),
                  })),
                )}
                {scope === "department"
                  ? picker(
                      t("work.goals.scope.department"),
                      department,
                      setDepartment,
                      departments,
                    )
                  : null}
                {scope === "project"
                  ? picker(
                      t("work.goals.scope.project"),
                      project,
                      setProject,
                      projects.map((p) => ({ value: p.uuid, label: p.name })),
                    )
                  : null}
              </>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                {t("form.cancel")}
              </Button>
              <Button
                type="submit"
                disabled={missing || form.formState.isSubmitting}
              >
                {t("work.goals.actions.save")}
              </Button>
            </DialogFooter>
          </form>
        </FormProvider>
      </DialogContent>
    </Dialog>
  );
}
