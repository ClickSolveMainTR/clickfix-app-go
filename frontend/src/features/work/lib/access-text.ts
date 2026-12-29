import type { WorkAccessReason } from "@/features/work/types";

type Translate = (
  key: string,
  params?: Record<string, string | number>,
) => string;

/** Name of a system role, or of the custom role itself. */
export function roleName(
  t: Translate,
  role: string,
  custom: { name: string } | null,
): string {
  return custom?.name ?? t(`work.projects.roles.${role}`);
}

/**
 * One reason in words: "Satış departmanında Düzenleyen, Destek ekibinin üyesi
 * olduğu için, 11 Oca 2027 tarihine kadar".
 */
export function reasonText(
  t: Translate,
  reason: WorkAccessReason,
  formatDate: (value: string) => string,
): string {
  const parts: string[] = [];
  if (reason.kind === "role" && reason.scope && reason.subject) {
    parts.push(
      t(`work.access.reason.scope.${reason.scope.type}`, {
        role: roleName(t, reason.role, reason.custom_role),
        name: reason.scope.name,
      }),
    );
    if (reason.subject.type !== "user") {
      parts.push(
        t(`work.access.reason.via.${reason.subject.type}`, {
          name: reason.subject.name,
        }),
      );
    }
  } else {
    parts.push(t(`work.access.reason.kind.${reason.kind}`));
  }
  if (reason.expires_at) {
    parts.push(
      t("work.access.reason.until", { date: formatDate(reason.expires_at) }),
    );
  }
  return parts.join(", ");
}
