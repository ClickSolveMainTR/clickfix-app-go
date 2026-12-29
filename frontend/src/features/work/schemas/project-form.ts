import { z } from "zod";

import { PROJECT_KEY_PATTERN } from "@/features/work/lib/project-key";
import type {
  WorkProjectDetail,
  WorkProjectInput,
} from "@/features/work/types";

export const PROJECT_ESTIMATIONS = [
  "inherit",
  "none",
  "story_points",
  "time_tracking",
] as const;

type Translate = (key: string) => string;

export const PROJECT_PRIVACIES = ["internal", "restricted", "private"] as const;

/** Client checks mirror `POST / PATCH /v1/work/projects` (TMS-20). */
export function createProjectSchema(t: Translate, noDepartments = false) {
  return z.object({
    name: z
      .string()
      .trim()
      .min(1, t("work.projects.validation.name_required"))
      .max(120, t("work.projects.validation.name_too_long")),
    key: z
      .string()
      .regex(PROJECT_KEY_PATTERN, t("work.projects.validation.key_format")),
    owner_department_uuid: z
      .string()
      .min(
        1,
        noDepartments
          ? t("work.projects.fields.owner_department_empty")
          : t("work.projects.validation.department_required"),
      ),
    privacy: z.enum(PROJECT_PRIVACIES),
    description: z
      .string()
      .trim()
      .max(10000, t("work.projects.validation.description_too_long")),
    label_required: z.boolean(),
    /** "inherit" follows the owner department; edit only. */
    estimation_measure: z.enum(PROJECT_ESTIMATIONS),
    /** Contributing departments; edit only. */
    department_uuids: z.array(z.string()),
  });
}

export type ProjectFormValues = z.infer<ReturnType<typeof createProjectSchema>>;

export const emptyProjectForm: ProjectFormValues = {
  name: "",
  key: "",
  owner_department_uuid: "",
  privacy: "internal",
  description: "",
  label_required: false,
  estimation_measure: "inherit",
  department_uuids: [],
};

export function projectToForm(project?: WorkProjectDetail): ProjectFormValues {
  if (!project) return emptyProjectForm;
  return {
    name: project.name,
    key: project.key,
    owner_department_uuid: project.owner_department.uuid,
    privacy: project.privacy,
    description: project.description,
    label_required: project.label_required,
    estimation_measure: project.estimation_measure ?? "inherit",
    department_uuids: project.departments.map((d) => d.uuid),
  };
}

/** The part of the form that `POST` and `PATCH /projects` take. */
export function formToProjectInput(
  values: ProjectFormValues,
): WorkProjectInput {
  const { department_uuids: _, estimation_measure, ...input } = values;
  return {
    ...input,
    estimation_measure:
      estimation_measure === "inherit" ? null : estimation_measure,
  };
}
