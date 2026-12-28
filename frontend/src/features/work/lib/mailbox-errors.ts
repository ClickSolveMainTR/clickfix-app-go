const BY_CODE: Record<string, string> = {
  WORK_MAILBOX_LINKED: "work.mailboxes.errors.linked",
  WORK_MAILBOX_CHANGED: "work.mailboxes.errors.changed",
  PROJECT_ARCHIVED: "work.mailboxes.errors.archived",
  FORBIDDEN: "work.mailboxes.errors.forbidden",
  TENANT_FORBIDDEN: "work.mailboxes.errors.forbidden",
};

/** The text for a refused change of an inbox (TMS-48), or null when there is none. */
export const mailboxErrorKey = (code: string): string | null =>
  BY_CODE[code] ?? null;
