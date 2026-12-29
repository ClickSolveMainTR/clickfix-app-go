import { z } from "zod";

type Translate = (key: string) => string;

/** Client checks mirror `PUT /v1/work/alert-rules/{rule}` (TMS-86). */
export function createAlertRuleSchema(t: Translate) {
  const whole = (maximum: number, message: string) =>
    z
      .string()
      .regex(/^\d{1,4}$/, message)
      .refine((value) => Number(value) >= 1 && Number(value) <= maximum, {
        message,
      });
  return z.object({
    enabled: z.boolean(),
    threshold: whole(1000, t("work.audit.rules.threshold_invalid")),
    window_minutes: whole(1440, t("work.audit.rules.window_invalid")),
  });
}

export type AlertRuleFormValues = z.infer<
  ReturnType<typeof createAlertRuleSchema>
>;
