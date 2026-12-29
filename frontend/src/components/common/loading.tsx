"use client";

import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

export function Loading({
  className,
  label,
}: {
  className?: string;
  label?: string;
}) {
  const { t } = useLocale();
  return (
    <div
      role="status"
      aria-live="polite"
      className={cn(
        "text-muted-foreground flex items-center justify-center gap-2 text-sm",
        className,
      )}
    >
      <span
        aria-hidden
        className="border-muted-foreground h-4 w-4 animate-spin rounded-full border-2 border-t-transparent motion-reduce:animate-none"
      />
      {label ? label : <span className="sr-only">{t("common.loading")}</span>}
    </div>
  );
}

export function PageLoader({ label }: { label?: string }) {
  return (
    <div className="flex min-h-[40vh] items-center justify-center">
      <Loading label={label} />
    </div>
  );
}
