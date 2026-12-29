type Failure = {
  code: string;
  details: readonly { field?: string; code?: string }[];
};

const BY_DETAIL: Record<string, string> = {
  "due_date.before_start": "work.tasks.validation.due_before_start",
  "label_uuids.required": "work.tasks.validation.label_required",
  "assignee_uuid.no_access": "work.tasks.errors.assignee_no_access",
  "mention_uuids.no_access": "work.tasks.errors.mention_no_access",
  "parent_uuid.cycle": "work.tasks.errors.parent_cycle",
  "task_uuid.cycle": "work.tasks.errors.dependency_cycle",
  "department_uuid.owner_department": "work.tasks.errors.owner_department",
};

/**
 * The text for a refused change of a task, or null when the message of the
 * error is good enough. Field problems come from the API in English.
 */
export function taskErrorKey({ code, details }: Failure): string | null {
  if (code === "WORK_TASK_CHANGED") return "work.tasks.errors.changed";
  for (const detail of details) {
    const known = BY_DETAIL[`${detail.field}.${detail.code}`];
    if (known) return known;
  }
  return null;
}

const BY_CODE: Record<string, string> = {
  WORK_STORY_POINTS_REQUIRED: "errors.codes.WORK_STORY_POINTS_REQUIRED",
  WORK_TIME_REQUIRED: "errors.codes.WORK_TIME_REQUIRED",
  WORK_TASK_CHANGED: "work.tasks.bulk.changed",
  NOT_FOUND: "work.tasks.bulk.not_found",
  // The status and the priority are refused for all tasks at once.
  VALIDATION_ERROR: "work.tasks.errors.assignee_no_access",
};

/** Why a bulk change left some tasks as they were (TMS-26). */
export const bulkReasonKey = (code: string) =>
  BY_CODE[code] ?? "work.tasks.bulk.failed";
