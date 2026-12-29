"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useCallback, useMemo, useState } from "react";
import { FormProvider, useForm, useWatch } from "react-hook-form";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import {
  AppCombobox,
  AppDatePicker,
  AppInput,
  AppMultiCombobox,
  AppSelect,
} from "@/components/forms";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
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
import { EstimateSuggestion } from "@/features/work/components/estimate-suggestion";
import { TaskEditor } from "@/features/work/components/task-editor";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import { useProjectMembers } from "@/features/work/hooks/use-projects";
import {
  useCreateTask,
  useProjectPeople,
} from "@/features/work/hooks/use-tasks";
import { showFormError } from "@/features/work/lib/form-errors";
import { requestErrorKey } from "@/features/work/lib/request-errors";
import { pointOptions } from "@/features/work/lib/story-points";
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
  WorkTaskDetail,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const toOptions = (items: WorkConfigItem[]) =>
  items.map(({ uuid, name }) => ({ value: uuid, label: name }));

/** What a task opened from a chat message (TMS-43) or a request (TMS-51) starts with. */
export type TaskFromSource = {
  title: string;
  description?: string;
  source_message_uuid?: string;
  request_uuid?: string;
};

function TaskForm({
  project,
  config,
  parent,
  source,
  onClose,
  onCreated,
}: {
  project: WorkProjectDetail;
  config: WorkConfig;
  parent?: { uuid: string };
  source?: TaskFromSource;
  onClose: () => void;
  onCreated?: (task: WorkTaskDetail) => void;
}) {
  const { t } = useLocale();
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const create = useCreateTask(project.uuid, source?.request_uuid);
  const members = useProjectMembers(project.uuid);
  const schema = useMemo(
    () => createTaskSchema(t, project.label_required),
    [project.label_required, t],
  );
  const defaultValues = useMemo(
    () => ({
      ...emptyTaskForm(config, parent?.uuid),
      title: source?.title ?? "",
      description: source?.description ?? "",
    }),
    [config, parent?.uuid, source?.title, source?.description],
  );
  const form = useForm<TaskFormValues>({
    resolver: zodResolver(schema),
    defaultValues,
  });
  const searchPeople = useProjectPeople(project.uuid);
  const [mentioned, setMentioned] = useState<string[]>([]);
  const points = useWatch({ control: form.control, name: "story_points" });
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
      const task = await create.mutateAsync({
        ...formToTaskInput(values),
        mention_uuids: mentioned,
        source_message_uuid: source?.source_message_uuid,
      });
      onClose();
      onCreated?.(task);
    } catch (error) {
      const key =
        source?.request_uuid && isApiError(error) && !error.isValidation
          ? requestErrorKey(error)
          : null;
      if (key) {
        appToast.error(t(key));
        return;
      }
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
        <div className="space-y-2">
          <Label>{t("work.tasks.fields.description")}</Label>
          <TaskEditor
            scope={project.uuid}
            projectKey={project.key}
            label={t("work.tasks.fields.description")}
            initial={source?.description}
            className="min-h-24!"
            searchPeople={searchPeople}
            searchTasks={searchTasks}
            onChange={({ markdown, mention_uuids }) => {
              form.setValue("description", markdown, { shouldDirty: true });
              setMentioned(mention_uuids);
            }}
          />
          {form.formState.errors.description ? (
            <p role="alert" className="text-destructive text-sm">
              {form.formState.errors.description.message}
            </p>
          ) : null}
        </div>
        <EstimateSuggestion project={project.uuid} />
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
          {parent ? null : (
            <AppCombobox
              name="parent_uuid"
              label={t("work.tasks.fields.parent")}
              description={t("work.tasks.fields.parent_hint")}
              placeholder={t("work.tasks.fields.parent_placeholder")}
              loadOptions={searchTasks}
              clearable
            />
          )}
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
                ...pointOptions(points === "none" ? "" : points, t),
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
  parent,
  source,
  onClose,
  onCreated,
}: {
  project: WorkProjectDetail;
  parent?: { uuid: string; code: string; title: string };
  source?: TaskFromSource;
  onClose: () => void;
  onCreated?: (task: WorkTaskDetail) => void;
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
      <DialogContent
        className="max-h-[90vh] overflow-y-auto sm:max-w-2xl"
        onEscapeKeyDown={(event) => {
          // In the editor it closes the list of people or tasks.
          if ((event.target as Element).closest("[data-lexical-editor]")) {
            event.preventDefault();
          }
        }}
      >
        <DialogHeader>
          <DialogTitle>
            {t(parent ? "work.tasks.subtask_title" : "work.tasks.create_title")}
          </DialogTitle>
          <DialogDescription>
            {parent
              ? t("work.tasks.subtask_description", {
                  name: `${parent.code} ${parent.title}`,
                })
              : t("work.tasks.create_description", { name: project.name })}
          </DialogDescription>
        </DialogHeader>
        {config.data ? (
          <TaskForm
            project={project}
            config={config.data}
            parent={parent}
            source={source}
            onClose={onClose}
            onCreated={onCreated}
          />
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
