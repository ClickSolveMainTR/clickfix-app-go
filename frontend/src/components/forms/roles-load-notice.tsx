"use client";

import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useLocale } from "@/providers/locale-provider";

/**
 * Shown under a role picker while its options load or after they failed, so
 * an empty list is not mistaken for "no roles".
 */
export function RolesLoadNotice({
  isLoading,
  isError,
  onRetry,
}: {
  isLoading?: boolean;
  isError?: boolean;
  onRetry?: () => void;
}) {
  const { t } = useLocale();
  if (isError) {
    return (
      <div
        role="alert"
        className="text-destructive flex items-center gap-2 text-sm"
      >
        {t("common.roles_failed")}
        {onRetry ? (
          <Button
            type="button"
            variant="link"
            size="sm"
            className="h-auto p-0"
            onClick={onRetry}
          >
            {t("common.retry")}
          </Button>
        ) : null}
      </div>
    );
  }
  if (isLoading) {
    return (
      <p
        role="status"
        className="text-muted-foreground flex items-center gap-2 text-sm"
      >
        <Loader2 className="size-4 animate-spin" aria-hidden />
        {t("common.roles_loading")}
      </p>
    );
  }
  return null;
}
