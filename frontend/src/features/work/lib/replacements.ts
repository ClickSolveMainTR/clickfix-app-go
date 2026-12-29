import { isApiError } from "@/lib/api/client";

/** A status in use that the new list has no match for. */
export type UnmatchedItem = { uuid: string; name: string };

/**
 * The statuses the API asks a new place for (TMS-22), or null when the error
 * is another one.
 */
export function unmatchedItems(error: unknown): UnmatchedItem[] | null {
  if (!isApiError(error) || error.code !== "WORK_CONFIG_REPLACEMENT_REQUIRED")
    return null;
  return error.details.flatMap(({ field, message }) =>
    field ? [{ uuid: field, name: message ?? "" }] : [],
  );
}
