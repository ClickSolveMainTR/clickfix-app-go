"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useEffect, useMemo, useRef, useState } from "react";
import { FormProvider, useForm, useWatch } from "react-hook-form";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import {
  AppInput,
  AppMultiCombobox,
  AppSelect,
  AppSwitch,
  AppTextarea,
  FormActions,
  FormSection,
} from "@/components/forms";
import { Button } from "@/components/ui/button";
import { useDepartmentOptions } from "@/features/departments";
import { ReplacementDialog } from "@/features/work/components/replacement-dialog";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  normalizeProjectKey,
  suggestProjectKey,
} from "@/features/work/lib/project-key";
import {
  type UnmatchedItem,
  unmatchedItems,
} from "@/features/work/lib/replacements";
import {
  createProjectSchema,
  emptyProjectForm,
  PROJECT_ESTIMATIONS,
  PROJECT_PRIVACIES,
  projectToForm,
  type ProjectFormValues,
} from "@/features/work/schemas/project-form";
import type {
  WorkConfigReplacement,
  WorkProjectDetail,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useUnsavedChangesGuard } from "@/hooks/use-unsaved-changes-guard";
import { useLocale } from "@/providers/locale-provider";

/**
 * Project form (create and edit, TMS-20). On create the key follows the name
 * until edited by hand.
 */
export function ProjectForm({
  project,
  disabled,
  onSubmit,
  onCancel,
  onDirtyChange,
}: {
  project?: WorkProjectDetail;
  disabled?: boolean;
  onSubmit: (
    values: ProjectFormValues,
    replacements?: WorkConfigReplacement[],
  ) => Promise<unknown>;
  onCancel?: () => void;
  onDirtyChange?: (dirty: boolean) => void;
}) {
  const { t } = useLocale();
  const departments = useDepartmentOptions();
  // The project's own departments stay readable without the permission to list
  // the others.
  const departmentOptions = useMemo(() => {
    const own = project
      ? [project.owner_department, ...project.departments]
      : [];
    const names = new Map(own.map((d) => [d.uuid, d.name]));
    for (const { value, label } of departments.options) names.set(value, label);
    return Array.from(names, ([value, label]) => ({ value, label }));
  }, [departments.options, project]);
  // Only a manager changes these; the API refuses them from a custom role that
  // edits settings (TMS-9).
  const managerOnly = disabled || (project && !project.can_manage);
  const noDepartments =
    !departments.isFetching && departmentOptions.length === 0;
  const schema = useMemo(
    () => createProjectSchema(t, noDepartments),
    [noDepartments, t],
  );
  // Not `dirtyFields.key`: the form also marks a suggested key as dirty.
  const keyEdited = useRef(Boolean(project));
  const form = useForm<ProjectFormValues>({
    resolver: zodResolver(schema),
    defaultValues: projectToForm(project),
  });
  // The owner is not a contributor as well. One picked before the owner changed
  // keeps its name here and is left out when the form is saved.
  const [owner, contributing] = useWatch({
    control: form.control,
    name: ["owner_department_uuid", "department_uuids"],
  });
  const contributorOptions = departmentOptions.filter(
    ({ value }) => value !== owner || contributing.includes(value),
  );
  const { getFieldState, setError, setValue } = form;
  const { isDirty, isSubmitting, isSubmitted } = form.formState;
  const lastVersionRef = useRef(project?.version);

  useEffect(() => {
    onDirtyChange?.(isDirty);
    return () => {
      onDirtyChange?.(false);
    };
  }, [isDirty, onDirtyChange]);

  useEffect(() => {
    if (!project || isDirty) return;
    if (lastVersionRef.current === project.version) return;
    lastVersionRef.current = project.version;
    keyEdited.current = true;
    form.reset(projectToForm(project));
  }, [project, isDirty, form]);

  // Statuses of tasks that the new owner department does not have.
  const [unmatched, setUnmatched] = useState<UnmatchedItem[] | null>(null);
  // Waits for the confirmation that the project becomes private.
  const [closing, setClosing] = useState(false);

  useUnsavedChangesGuard(isDirty && !isSubmitting);

  const changeName = (name: string) => {
    setValue("name", name, { shouldDirty: true, shouldValidate: isSubmitted });
    if (keyEdited.current) return;
    setValue("key", suggestProjectKey(name), { shouldValidate: isSubmitted });
  };

  const save = async (
    values: ProjectFormValues,
    replacements?: WorkConfigReplacement[],
  ) => {
    try {
      await onSubmit(values, replacements);
      setUnmatched(null);
      // Saved: the leave prompt stops.
      form.reset(values);
    } catch (error) {
      const items = unmatchedItems(error);
      setUnmatched(items);
      if (items) return;
      // The caller opens projects somewhere, but not in this department.
      if (!project && isApiError(error) && error.isForbidden) {
        setError("owner_department_uuid", {
          type: "server",
          message: t("work.projects.validation.department_forbidden"),
        });
        return;
      }
      showFormError(
        error,
        setError,
        Object.keys(emptyProjectForm) as (keyof ProjectFormValues)[],
        { key: t("work.projects.validation.key_taken") },
        t("common.error_generic"),
      );
    }
  };
  const submit = form.handleSubmit((values) => {
    if (
      project &&
      project.privacy !== "private" &&
      values.privacy === "private"
    ) {
      setClosing(true);
      return;
    }
    return save(values);
  });

  return (
    <FormProvider {...form}>
      <form className="space-y-6" onSubmit={submit} noValidate>
        <FormSection
          title={t("work.projects.form.section_general")}
          description={t("work.projects.form.section_general_desc")}
          columns={2}
        >
          <AppInput
            name="name"
            label={t("work.projects.fields.name")}
            placeholder={t("work.projects.fields.name_placeholder")}
            maxLength={120}
            autoFocus={!project}
            disabled={disabled}
            onChange={(event) => changeName(event.target.value)}
          />
          <AppInput
            name="key"
            label={t("work.projects.fields.key")}
            description={
              project?.has_tasks
                ? t("work.projects.fields.key_locked_hint")
                : t("work.projects.fields.key_hint")
            }
            autoComplete="off"
            disabled={managerOnly || project?.has_tasks}
            onChange={(event) => {
              const key = normalizeProjectKey(event.target.value);
              // Uncontrolled input: write the cleaned value back.
              event.target.value = key;
              keyEdited.current = key !== "";
              setValue("key", key, {
                shouldDirty: true,
                shouldValidate: isSubmitted || getFieldState("key").invalid,
              });
            }}
          />
          <AppTextarea
            name="description"
            label={t("work.projects.fields.description")}
            className="sm:col-span-2"
            rows={3}
            disabled={disabled}
          />
          {project ? (
            <AppSwitch
              name="label_required"
              label={t("work.projects.fields.label_required")}
              description={t("work.projects.fields.label_required_hint")}
              className="sm:col-span-2"
              disabled={disabled}
            />
          ) : null}
          {project ? (
            <AppSelect
              name="estimation_measure"
              label={t("work.estimation.title")}
              description={`${t("work.estimation.effective", {
                measure: t(
                  `work.estimation.${project.effective_estimation_measure}`,
                ),
              })}. ${t("work.estimation.options_hint")}`}
              options={PROJECT_ESTIMATIONS.map((value) => ({
                value,
                label: t(`work.estimation.${value}`),
              }))}
              className="sm:col-span-2"
              disabled={managerOnly}
            />
          ) : null}
        </FormSection>
        <FormSection
          title={t("work.projects.form.section_access")}
          description={t("work.projects.form.section_access_desc")}
          columns={2}
        >
          <AppSelect
            name="owner_department_uuid"
            label={t("work.projects.fields.owner_department")}
            description={
              noDepartments
                ? t("work.projects.fields.owner_department_empty")
                : t("work.projects.fields.owner_department_hint")
            }
            placeholder={t("work.projects.fields.owner_department_placeholder")}
            options={departmentOptions}
            disabled={managerOnly || departmentOptions.length === 0}
          />
          <AppSelect
            name="privacy"
            label={t("work.projects.fields.privacy")}
            description={t("work.projects.fields.privacy_hint")}
            options={PROJECT_PRIVACIES.map((value) => ({
              value,
              label: t(`work.projects.privacy.${value}`),
            }))}
            disabled={managerOnly}
          />
          {project ? (
            <AppMultiCombobox
              name="department_uuids"
              label={t("work.projects.fields.departments")}
              description={t("work.projects.fields.departments_hint")}
              placeholder={t("work.projects.fields.departments_placeholder")}
              options={contributorOptions}
              className="sm:col-span-2"
              disabled={disabled}
            />
          ) : null}
        </FormSection>
        {disabled ? null : (
          <FormActions>
            {onCancel ? (
              <Button type="button" variant="outline" onClick={onCancel}>
                {t("form.cancel")}
              </Button>
            ) : null}
            <Button
              type="submit"
              disabled={isSubmitting || (Boolean(project) && !isDirty)}
            >
              {project
                ? t("work.projects.actions.save")
                : t("work.projects.actions.create")}
            </Button>
          </FormActions>
        )}
      </form>
      {unmatched ? (
        <ReplacementDialog
          items={unmatched}
          scope={{ type: "department", uuid: owner }}
          isPending={isSubmitting}
          onCancel={() => setUnmatched(null)}
          onSubmit={(replacements) =>
            void form.handleSubmit((values) => save(values, replacements))()
          }
        />
      ) : null}
      <ConfirmDialog
        open={closing}
        title={t("work.projects.private_confirm_title")}
        description={t("work.projects.private_confirm_description")}
        confirmLabel={t("work.projects.private_confirm")}
        onCancel={() => setClosing(false)}
        onConfirm={() => {
          setClosing(false);
          void form.handleSubmit((values) => save(values))();
        }}
      />
    </FormProvider>
  );
}
