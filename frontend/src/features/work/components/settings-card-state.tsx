"use client";

import { ErrorState } from "@/components/common/error-state";
import { Skeleton } from "@/components/ui/skeleton";
import { useLocale } from "@/providers/locale-provider";

/** What a card of `/work/settings` shows while it has no data (CF-335). */
export function SettingsCardState({
  query,
}: {
  query: { isError: boolean; refetch: () => unknown };
}) {
  const { t } = useLocale();
  if (!query.isError) return <Skeleton className="h-32 w-full shrink-0" />;
  return (
    <ErrorState
      title={t("common.error_generic")}
      description={t("work.config.load_failed")}
      onRetry={() => void query.refetch()}
    />
  );
}
