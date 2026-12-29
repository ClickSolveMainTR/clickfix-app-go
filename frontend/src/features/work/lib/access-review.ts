import type { WorkAccessGrant, WorkAccessReview } from "@/features/work/types";

type Translate = (
  key: string,
  params?: Record<string, string | number>,
) => string;

/** "2027, 1. çeyrek" for the first day of a quarter. */
export function quarterText(t: Translate, period: string): string {
  const [year, month] = period.split("-").map(Number);
  return t("work.reviews.quarter", { year, quarter: (month + 2) / 3 });
}

export function isOverdue(
  review: Pick<WorkAccessReview, "status" | "due_at">,
  now = new Date(),
): boolean {
  return review.status === "open" && new Date(review.due_at) < now;
}

/** "Satış departmanında Düzenleyen, 11.01.2027 tarihine kadar". */
export function grantText(
  t: Translate,
  grant: WorkAccessGrant,
  formatDate: (value: string) => string,
  now = new Date(),
): string {
  const parts = [
    t(`work.reviews.grant.${grant.scope.type}`, {
      role: grant.custom_role?.name ?? t(`work.projects.roles.${grant.role}`),
      name: grant.scope.name,
    }),
  ];
  if (grant.starts_at && new Date(grant.starts_at) > now) {
    parts.push(
      t("work.reviews.grant.starts", { date: formatDate(grant.starts_at) }),
    );
  }
  if (grant.expires_at) {
    parts.push(
      t("work.access.reason.until", { date: formatDate(grant.expires_at) }),
    );
  }
  return parts.join(", ");
}
