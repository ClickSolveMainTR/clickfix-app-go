import { z } from "zod";

type Translate = (key: string) => string;

/** Client checks mirror `POST /v1/work/privacy/notices` (TMS-82). */
export function createPrivacyNoticeSchema(t: Translate) {
  return z.object({
    title: z
      .string()
      .trim()
      .min(1, t("work.privacy.title_required"))
      .max(200, t("work.privacy.title_too_long")),
    body: z
      .string()
      .trim()
      .min(1, t("work.privacy.body_required"))
      .max(50_000, t("work.privacy.body_too_long")),
  });
}

export type PrivacyNoticeFormValues = z.infer<
  ReturnType<typeof createPrivacyNoticeSchema>
>;
