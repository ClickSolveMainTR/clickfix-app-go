import { z } from "zod";

import type { WorkRolePermission } from "@/features/work/types";

type Translate = (key: string) => string;

/** Client checks mirror `/v1/work/departments/{uuid}/roles` (TMS-9). */
export function createCustomRoleSchema(t: Translate) {
  return z.object({
    name: z
      .string()
      .trim()
      .min(1, t("work.access.custom.name_required"))
      .max(100, t("work.access.custom.name_too_long")),
    description: z
      .string()
      .trim()
      .max(500, t("work.access.custom.description_too_long")),
    permissions: z.array(z.custom<WorkRolePermission>()),
  });
}

export type CustomRoleFormValues = z.infer<
  ReturnType<typeof createCustomRoleSchema>
>;

/** Minutes offered for break-glass access; the API takes 15 to 240. */
export const BREAK_GLASS_MINUTES = ["15", "30", "60", "120", "240"] as const;

/** Client checks mirror `POST /v1/work/break-glass` (TMS-13). */
export function createBreakGlassSchema(t: Translate) {
  return z.object({
    reason: z
      .string()
      .trim()
      .min(10, t("work.access.break_glass.reason_too_short"))
      .max(500, t("work.access.break_glass.reason_too_long")),
    duration_minutes: z.enum(BREAK_GLASS_MINUTES),
  });
}

export type BreakGlassFormValues = z.infer<
  ReturnType<typeof createBreakGlassSchema>
>;

const roleAndDays = (t: Translate) => ({
  role: z.enum(["viewer", "editor"]),
  duration_days: z
    .string()
    .regex(/^([1-9]|[12]\d|30)$/, t("work.approvals.days_invalid")),
});

const accessReason = (t: Translate, minimum: number, tooShort: string) =>
  z
    .string()
    .trim()
    .min(minimum, t(tooShort))
    .max(500, t("work.approvals.reason_too_long"));

/** Client checks mirror `POST /v1/work/projects/{uuid}/access-requests` (TMS-62). */
export function createAccessRequestSchema(t: Translate) {
  return z.object({
    ...roleAndDays(t),
    reason: accessReason(t, 10, "work.approvals.reason_too_short"),
  });
}

export type AccessRequestFormValues = z.infer<
  ReturnType<typeof createAccessRequestSchema>
>;

export function createAccessApprovalSchema(t: Translate) {
  return z.object(roleAndDays(t));
}

export type AccessApprovalFormValues = z.infer<
  ReturnType<typeof createAccessApprovalSchema>
>;

export function createAccessRejectionSchema(t: Translate) {
  return z.object({
    reason: accessReason(t, 1, "work.approvals.reason_required"),
  });
}

export type AccessRejectionFormValues = z.infer<
  ReturnType<typeof createAccessRejectionSchema>
>;
