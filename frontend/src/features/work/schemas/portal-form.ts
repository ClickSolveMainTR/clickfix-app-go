import { z } from "zod";

type Translate = (key: string) => string;

/** Client checks mirror `/v1/work/portal/{organization}/auth` (TMS-44). */
export function createPortalEmailSchema(t: Translate) {
  return z.object({
    email: z
      .string()
      .trim()
      .max(254, t("work.projects.validation.customer_email"))
      .pipe(z.email(t("work.projects.validation.customer_email"))),
  });
}

/** Codes are pasted from the mail, sometimes with spaces. */
export function createPortalCodeSchema(t: Translate) {
  return z.object({
    code: z
      .string()
      .transform((value) => value.replace(/\s/g, ""))
      .pipe(z.string().regex(/^\d{6}$/, t("work.portal.sign_in.code_invalid"))),
  });
}
