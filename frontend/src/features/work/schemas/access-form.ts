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
