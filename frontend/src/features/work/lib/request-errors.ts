type Failure = {
  code: string;
  details: readonly { field?: string; code?: string }[];
};

const BY_CODE: Record<string, string> = {
  WORK_REQUEST_LINKED: "work.requests.errors.linked",
  WORK_REQUEST_MERGED: "work.requests.errors.merged",
  WORK_REQUEST_CHANGED: "work.requests.errors.changed",
  // Gone from the inbox, or somebody else decided about it first.
  NOT_FOUND: "work.requests.errors.changed",
  PROJECT_ARCHIVED: "work.projects.archived_notice",
  AI_GUARD_REJECTED: "work.requests.errors.ai_rejected",
  FORBIDDEN: "work.requests.errors.forbidden",
  TENANT_FORBIDDEN: "work.requests.errors.forbidden",
};

const BY_DETAIL: Record<string, string> = {
  "status_uuid.refused": "work.requests.errors.not_resolvable",
  "status_uuid.not_found": "work.requests.errors.changed",
  "category_uuid.not_found": "work.requests.errors.changed",
  "project_uuid.archived": "work.request_targets.errors.archived",
  "project_uuid.not_found": "work.requests.errors.changed",
  "department_uuid.not_found": "work.requests.errors.changed",
  "inbox_uuid.inactive": "work.requests.errors.inbox_inactive",
};

/** The text for a refused change of a request (TMS-46), or null when there is none. */
export function requestErrorKey({ code, details }: Failure): string | null {
  for (const detail of details) {
    const known = BY_DETAIL[`${detail.field}.${detail.code}`];
    if (known) return known;
  }
  return BY_CODE[code] ?? null;
}
