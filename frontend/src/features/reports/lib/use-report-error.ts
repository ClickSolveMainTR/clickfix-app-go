"use client";

import { isApiError } from "@/lib/api";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/**
 * Mutation error toast. API errors already get one from the global handler,
 * so only other failures are toasted here.
 */
export function useReportError() {
  const { t } = useLocale();
  return (error: unknown) => {
    if (!isApiError(error)) appToast.error(t("reports.toast.failed"));
  };
}
