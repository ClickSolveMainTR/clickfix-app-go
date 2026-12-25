"use client";

import { useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { MultiCombobox } from "@/components/forms/app-multi-combobox";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { DatePicker } from "@/components/ui/date-picker";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { ItemChip, TaskLink } from "@/features/work/components/task-parts";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import {
  isBlocked,
  useSearchTasks,
  useTaskPeople,
  useUpdateTask,
} from "@/features/work/hooks/use-tasks";
import { STORY_POINTS } from "@/features/work/schemas/task-form";
import type {
  WorkConfigItem,
  WorkProjectDetail,
  WorkTaskDetail,
  WorkTaskPatch,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

const NONE = "none";

/** The current item stays in the list when the configuration has not loaded. */
function withCurrent(items: WorkConfigItem[] | undefined, now: WorkConfigItem) {
  const list = items ?? [];
  return list.some((item) => item.uuid === now.uuid) ? list : [now, ...list];
}

function Field({
  id,
  label,
  children,
}: {
  id: string;
  label: string;
  children: React.ReactNode;
}) {
  return (
    <div className="min-w-0 space-y-1.5">
      <Label htmlFor={id} className="text-muted-foreground font-normal">
        {label}
      </Label>
      {children}
    </div>
  );
}

function ItemSelect({
  id,
  value,
  items,
  disabled,
  onChange,
}: {
  id: string;
  value: string;
  items: WorkConfigItem[];
  disabled: boolean;
  onChange: (uuid: string) => void;
}) {
  return (
    <Select value={value} disabled={disabled} onValueChange={onChange}>
      <SelectTrigger id={id} className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {items.map((item) => (
          <SelectItem key={item.uuid} value={item.uuid}>
            <ItemChip item={item} />
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * The fields of a task. Each one saves as soon as it changes. A department the
 * task is dispatched to changes status, assignee and story points only.
 */
export function TaskFieldsCard({
  task,
  project,
}: {
  task: WorkTaskDetail;
  /** Missing for who does not see the project. */
  project?: WorkProjectDetail;
}) {
  const { t } = useLocale();
  const update = useUpdateTask(task);
  const config = useWorkConfig({
    type: "project",
    uuid: task.via_dispatch ? "" : task.project.uuid,
  }).data;
  const loadPeople = useTaskPeople(task);
  const loadTasks = useSearchTasks(task.project.uuid, [task.uuid]);
  const [blocked, setBlocked] = useState<{
    status: string;
    tasks: string[];
  } | null>(null);
  const save = (body: Omit<WorkTaskPatch, "version">) => update.mutate(body);
  const saveStatus = (status: string, ignore = false) =>
    update.mutate(
      { status_uuid: status, ignore_blockers: ignore || undefined },
      {
        onSuccess: () => setBlocked(null),
        onError: (error) =>
          setBlocked(
            isBlocked(error) && isApiError(error)
              ? {
                  status,
                  tasks: error.details.flatMap((d) => d.message ?? []),
                }
              : null,
          ),
      },
    );
  // One change at a time: the next one needs the version this one gives.
  const locked = !task.can_edit || update.isPending;
  const workLocked = !task.can_work || update.isPending;
  const points = task.story_points === null ? NONE : String(task.story_points);
  const showPoints =
    !project ||
    project.effective_estimation_measure === "story_points" ||
    task.story_points !== null;

  return (
    <EntitySectionCard
      title={t("work.tasks.details_title")}
      contentClassName="grid gap-4 sm:grid-cols-2 lg:grid-cols-1"
    >
      <Field id="task-status" label={t("work.tasks.fields.status")}>
        <ItemSelect
          id="task-status"
          value={task.status.uuid}
          items={withCurrent(
            task.via_dispatch ? task.statuses : config?.statuses.items,
            task.status,
          )}
          disabled={workLocked}
          onChange={(uuid) => saveStatus(uuid)}
        />
      </Field>
      <Field id="task-assignee" label={t("work.tasks.fields.assignee")}>
        <AsyncCombobox
          id="task-assignee"
          value={task.assignee?.uuid ?? ""}
          initialOptions={
            task.assignee
              ? [
                  {
                    value: task.assignee.uuid,
                    label: `${task.assignee.name} ${task.assignee.surname}`,
                  },
                ]
              : []
          }
          loadOptions={loadPeople}
          placeholder={t("work.tasks.unassigned")}
          disabled={workLocked}
          clearable
          onValueChange={(uuid) => save({ assignee_uuid: uuid || null })}
        />
      </Field>
      <Field id="task-priority" label={t("work.tasks.fields.priority")}>
        <ItemSelect
          id="task-priority"
          value={task.priority.uuid}
          items={withCurrent(config?.priorities.items, task.priority)}
          disabled={locked}
          onChange={(uuid) => save({ priority_uuid: uuid })}
        />
      </Field>
      <Field id="task-start" label={t("work.tasks.fields.start_date")}>
        <DatePicker
          id="task-start"
          value={task.start_date ?? ""}
          placeholder={t("work.tasks.no_date")}
          disabled={locked}
          onChange={(day) => save({ start_date: day || null })}
        />
      </Field>
      <Field id="task-due" label={t("work.tasks.fields.due_date")}>
        <DatePicker
          id="task-due"
          value={task.due_date ?? ""}
          placeholder={t("work.tasks.no_date")}
          disabled={locked}
          onChange={(day) => save({ due_date: day || null })}
        />
      </Field>
      {showPoints ? (
        <Field id="task-points" label={t("work.tasks.fields.story_points")}>
          <Select
            value={points}
            disabled={workLocked}
            onValueChange={(value) =>
              save({ story_points: value === NONE ? null : Number(value) })
            }
          >
            <SelectTrigger id="task-points" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NONE}>
                {t("work.tasks.fields.story_points_placeholder")}
              </SelectItem>
              {(points === NONE || STORY_POINTS.includes(points)
                ? STORY_POINTS
                : [points, ...STORY_POINTS]
              ).map((value) => (
                <SelectItem key={value} value={value}>
                  {value}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      ) : null}
      <Field id="task-labels" label={t("work.tasks.fields.labels")}>
        {task.can_edit ? (
          <MultiCombobox
            id="task-labels"
            value={task.labels.map((label) => label.uuid)}
            options={(config?.labels.items ?? task.labels).map((label) => ({
              value: label.uuid,
              label: label.name,
            }))}
            placeholder={t("work.tasks.fields.labels_placeholder")}
            emptyText={t("work.tasks.fields.labels_empty")}
            disabled={locked}
            onValueChange={(uuids) => save({ label_uuids: uuids })}
          />
        ) : task.labels.length ? (
          <div className="flex flex-wrap gap-x-3 gap-y-1">
            {task.labels.map((label) => (
              <ItemChip key={label.uuid} item={label} />
            ))}
          </div>
        ) : (
          <p className="text-sm">{t("work.tasks.no_labels")}</p>
        )}
      </Field>
      {task.via_dispatch ? null : (
        <Field id="task-parent" label={t("work.tasks.fields.parent")}>
          <AsyncCombobox
            id="task-parent"
            value={task.parent?.uuid ?? ""}
            initialOptions={
              task.parent
                ? [
                    {
                      value: task.parent.uuid,
                      label: `${task.parent.code} ${task.parent.title}`,
                    },
                  ]
                : []
            }
            loadOptions={loadTasks}
            placeholder={t("work.tasks.no_parent")}
            disabled={locked}
            clearable
            onValueChange={(uuid) => save({ parent_uuid: uuid || null })}
          />
          {task.parent ? (
            <div className="flex min-w-0">
              <TaskLink task={task.parent} />
            </div>
          ) : null}
        </Field>
      )}
      <ConfirmDialog
        open={Boolean(blocked)}
        title={t("work.tasks.blocked_title")}
        description={
          blocked?.tasks.length
            ? t("work.tasks.blocked_description", {
                tasks: blocked.tasks.join(", "),
              })
            : t("work.tasks.blocked_hidden")
        }
        confirmLabel={t("work.tasks.actions.continue_anyway")}
        isPending={update.isPending}
        onCancel={() => setBlocked(null)}
        onConfirm={() => {
          if (blocked) saveStatus(blocked.status, true);
        }}
      />
    </EntitySectionCard>
  );
}
