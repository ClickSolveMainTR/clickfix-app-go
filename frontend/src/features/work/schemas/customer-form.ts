import { z } from "zod";

type Translate = (key: string) => string;

export const CUSTOMER_ROLES = ["own", "all"] as const;

/** Client checks mirror `/v1/work/projects/{uuid}/customers` (TMS-45). */
export function createCustomerSchema(t: Translate) {
  return z.object({
    email: z
      .string()
      .trim()
      .max(254, t("work.projects.validation.customer_email"))
      .pipe(z.email(t("work.projects.validation.customer_email"))),
    role: z.enum(CUSTOMER_ROLES),
  });
}

export type CustomerFormValues = z.infer<
  ReturnType<typeof createCustomerSchema>
>;

/** The name asked from a customer who opens a portal account. */
export function createPortalNameSchema(t: Translate) {
  return z.object({
    name: z
      .string()
      .trim()
      .min(1, t("work.portal.invite.name_required"))
      .max(120, t("work.portal.invite.name_too_long")),
  });
}
