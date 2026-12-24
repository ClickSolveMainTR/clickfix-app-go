import type { FieldValues, Path, UseFormSetError } from "react-hook-form";

import { isApiError } from "@/lib/api/client";
import { appToast } from "@/providers/toast-provider";

/**
 * Shows a failed save on the form: a taken value and field problems under
 * their inputs, anything else as a toast. `taken` maps the fields that must be
 * unique to their message.
 */
export function showFormError<T extends FieldValues>(
  error: unknown,
  setError: UseFormSetError<T>,
  fields: readonly Path<T>[],
  taken: Partial<Record<Path<T>, string>>,
  fallback: string,
) {
  if (isApiError(error) && (error.isValidation || error.status === 409)) {
    const messages = error.fieldErrors();
    const known = fields.filter((field) => messages[field]);
    for (const [index, field] of known.entries()) {
      const message =
        (error.status === 409 ? taken[field] : undefined) ?? messages[field];
      setError(
        field,
        { type: "server", message },
        { shouldFocus: index === 0 },
      );
    }
    if (known.length) return;
  }
  appToast.error(error instanceof Error ? error.message : fallback);
}
