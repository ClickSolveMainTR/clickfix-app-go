import { z } from "zod";

import type { WorkConfig, WorkTaskInput } from "@/features/work/types";

/** The API takes 0-999; people pick from this scale. */
export const STORY_POINTS = ["1", "2", "3", "5", "8", "13", "21"];

type Translate = (key: string) => string;

/** Client checks mirror `POST /v1/work/projects/{uuid}/tasks` (TMS-22). */
export function createTaskSchema(t: Translate, labelRequired: boolean) {
  return z
    .object({
      title: z
        .string()
        .trim()
        .min(1, t("work.tasks.validation.title_required"))
        .max(300, t("work.tasks.validation.title_too_long")),
      description: z
        .string()
        .max(50000, t("work.tasks.validation.description_too_long")),
      status_uuid: z.string(),
      priority_uuid: z.string(),
      label_uuids: z
        .array(z.string())
        .min(labelRequired ? 1 : 0, t("work.tasks.validation.label_required")),
      assignee_uuid: z.string(),
      parent_uuid: z.string(),
      start_date: z.string(),
      due_date: z.string(),
      // "" or "none" leave the task without points.
      story_points: z.string(),
    })
    .refine(
      // Days like 2026-12-24 sort as text.
      ({ start_date, due_date }) =>
        !start_date || !due_date || start_date <= due_date,
      {
        path: ["due_date"],
        message: t("work.tasks.validation.due_before_start"),
      },
    );
}

export type TaskFormValues = z.infer<ReturnType<typeof createTaskSchema>>;

/** A new task starts in the first "todo" status with the default priority. */
export function emptyTaskForm(config: WorkConfig, parent = ""): TaskFormValues {
  return {
    title: "",
    description: "",
    status_uuid:
      config.statuses.items.find((item) => item.category === "todo")?.uuid ??
      "",
    priority_uuid:
      config.priorities.items.find((item) => item.is_default)?.uuid ?? "",
    label_uuids: [],
    assignee_uuid: "",
    parent_uuid: parent,
    start_date: "",
    due_date: "",
    story_points: "",
  };
}

export function formToTaskInput(values: TaskFormValues): WorkTaskInput {
  return {
    title: values.title,
    description: values.description,
    status_uuid: values.status_uuid,
    priority_uuid: values.priority_uuid,
    label_uuids: values.label_uuids,
    assignee_uuid: values.assignee_uuid || null,
    parent_uuid: values.parent_uuid || null,
    start_date: values.start_date || null,
    due_date: values.due_date || null,
    story_points:
      values.story_points && values.story_points !== "none"
        ? Number(values.story_points)
        : null,
  };
}
