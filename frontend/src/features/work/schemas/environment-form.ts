import { z } from "zod";

import type { WorkProjectEnvironment } from "@/features/work/types";

type Translate = (key: string) => string;

export const ENVIRONMENT_KINDS = ["prod", "stage", "dev"] as const;

/** Same rule as the API: a web address without a user name or password. */
function isWebAddress(value: string) {
  try {
    const url = new URL(value);
    return /^https?:$/.test(url.protocol) && !url.username && !url.password;
  } catch {
    return false;
  }
}

/** Client checks mirror `/v1/work/projects/{uuid}/environments` (TMS-20). */
export function createEnvironmentSchema(t: Translate) {
  return z.object({
    name: z
      .string()
      .trim()
      .min(1, t("work.projects.validation.env_name_required"))
      .max(80, t("work.projects.validation.env_name_too_long")),
    kind: z.enum(ENVIRONMENT_KINDS),
    url: z
      .string()
      .trim()
      .max(2000, t("work.projects.validation.env_url"))
      .refine(
        (value) => value === "" || isWebAddress(value),
        t("work.projects.validation.env_url"),
      ),
  });
}

export type EnvironmentFormValues = z.infer<
  ReturnType<typeof createEnvironmentSchema>
>;

export function environmentToForm(
  environment?: WorkProjectEnvironment,
): EnvironmentFormValues {
  return {
    name: environment?.name ?? "",
    kind: environment?.kind ?? "prod",
    url: environment?.url ?? "",
  };
}
