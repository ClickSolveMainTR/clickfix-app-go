"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useCallback, useMemo } from "react";
import { FormProvider, useForm } from "react-hook-form";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import {
  AppCombobox,
  AppDatePicker,
  AppInput,
  AppMultiCombobox,
  AppSelect,
  AppTextarea,
} from "@/components/forms";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { personName } from "@/features/teams/types";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import { useProjectMembers } from "@/features/work/hooks/use-projects";
import { useCreateTask } from "@/features/work/hooks/use-tasks";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  createTaskSchema,
  emptyTaskForm,
  formToTaskInput,
  type TaskFormValues,
} from "@/features/work/schemas/task-form";
import { tasksService } from "@/features/work/services/tasks.service";
import type {
  WorkConfig,
  WorkConfigItem,
  WorkProjectDetail,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/** The API takes 0-999; people pick from this scale. */
const STORY_POINTS = ["1", "2", "3", "5", "8", "13", "21"];

const toOptions = (items: WorkConfigItem[]) =>
  items.map(({ uuid, name }) => ({ value: uuid, label: name }));

function TaskForm({
  project,
  config,
  onClose,
}: {
  project: WorkProjectDetail;
  config: WorkConfig;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const create = useCreateTask(project.uuid);
  const members = useProjectMembers(project.uuid);
  const schema = useMemo(
    () => createTaskSchema(t, project.label_required),
    [project.label_required, t],
  );
  const defaultValues = useMemo(() => emptyTaskForm(config), [config]);
  const form = useForm<TaskFormValues>({
    resolver: zodResolver(schema),
    defaultValues,
  });
  const searchTasks = useCallback(
    async (q: string) => {
      const page = await tasksService.list(slug, project.uuid, {
        limit: 20,
        q: q || undefined,
      });
      return page.items.map((task) => ({
        value: task.uuid,
        label: `${task.code} ${task.title}`,
      }));
    },
    [project.uuid, slug],
  );
  const submit = form.handleSubmit(async (values) => {
    try {
      await create.mutateAsync(formToTaskInput(values));
      onClose();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        Object.keys(defaultValues) as (keyof TaskFormValues)[],
        {},
        t("common.error_generic"),
      );
    }
  });

  return (
    <FormProvider {...form}>
      <form className="space-y-4" onSubmit={submit} noValidate>
        <AppInput
          name="title"
          label={t("work.tasks.fields.title")}
          maxLength={300}
          autoFocus
        />
        <AppTextarea
          name="description"
          label={t("work.tasks.fields.description")}
          rows={4}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <AppSelect
            name="status_uuid"
            label={t("work.tasks.fields.status")}
            options={toOptions(config.statuses.items)}
          />
          <AppSelect
            name="priority_uuid"
            label={t("work.tasks.fields.priority")}
            options={toOptions(config.priorities.items)}
          />
          <AppCombobox
            name="assignee_uuid"
            label={t("work.tasks.fields.assignee")}
            placeholder={t("work.tasks.fields.assignee_placeholder")}
            options={(members.data ?? []).map((member) => ({
              value: member.uuid,
              label: personName(member),
              description: member.email,
            }))}
            clearable
          />
          <AppCombobox
            name="parent_uuid"
            label={t("work.tasks.fields.parent")}
            description={t("work.tasks.fields.parent_hint")}
            placeholder={t("work.tasks.fields.parent_placeholder")}
            loadOptions={searchTasks}
            clearable
          />
          <AppDatePicker
            name="start_date"
            label={t("work.tasks.fields.start_date")}
          />
          <AppDatePicker
            name="due_date"
            label={t("work.tasks.fields.due_date")}
          />
          {project.effective_estimation_measure === "story_points" ? (
            <AppSelect
              name="story_points"
              label={t("work.tasks.fields.story_points")}
              description={t("work.tasks.fields.story_points_hint")}
              placeholder={t("work.tasks.fields.story_points_placeholder")}
              options={[
                {
                  value: "none",
                  label: t("work.tasks.fields.story_points_placeholder"),
                },
                ...STORY_POINTS.map((value) => ({ value, label: value })),
              ]}
            />
          ) : null}
          <AppMultiCombobox
            name="label_uuids"
            label={t("work.tasks.fields.labels")}
            description={
              project.label_required
                ? t("work.tasks.fields.labels_required_hint")
                : undefined
            }
            placeholder={t("work.tasks.fields.labels_placeholder")}
            emptyText={t("work.tasks.fields.labels_empty")}
            options={toOptions(config.labels.items)}
            className="sm:col-span-2"
          />
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button type="submit" disabled={form.formState.isSubmitting}>
            {t("work.tasks.actions.create")}
          </Button>
        </DialogFooter>
      </form>
    </FormProvider>
  );
}

/** "Görev oluştur" of a project; with a parent it is a subtask (TMS-22). */
export function TaskCreateDialog({
  project,
  onClose,
}: {
  project: WorkProjectDetail;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const config = useWorkConfig({ type: "project", uuid: project.uuid });
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t("work.tasks.create_title")}</DialogTitle>
          <DialogDescription>
            {t("work.tasks.create_description", { name: project.name })}
          </DialogDescription>
        </DialogHeader>
        {config.data ? (
          <TaskForm project={project} config={config.data} onClose={onClose} />
        ) : config.isError ? (
          <ErrorState
            title={t("common.error_generic")}
            description={t("work.config.load_failed")}
            onRetry={() => void config.refetch()}
            retryLabel={t("common.retry")}
          />
        ) : (
          <Loading label={t("common.loading")} />
        )}
      </DialogContent>
    </Dialog>
  );
}
