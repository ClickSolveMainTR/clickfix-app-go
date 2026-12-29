"use client";

import { ErrorState } from "@/components/common/error-state";
import { useReportError } from "@/lib/observability/use-report-error";
import { useLocale } from "@/providers/locale-provider";

/** Shared body for route `error.tsx` boundaries: report, explain, retry. */
export function RouteError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  const { t } = useLocale();
  useReportError(error);

  return (
    <ErrorState
      className="m-4"
      title={t("common.error_generic")}
      description={t("common.error_boundary_description")}
      onRetry={reset}
      retryLabel={t("common.retry")}
    />
  );
}
