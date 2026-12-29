"use client";

import { ErrorState } from "@/components/common/error-state";
import { EntitySectionCard } from "@/components/entity";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { AccessReviewsCard } from "@/features/work/components/access-reviews-card";
import {
  useAccessReviewSettings,
  useSaveAccessReviewSettings,
} from "@/features/work/hooks/use-access-reviews";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** "Gözden geçirme" tab: turns the quarterly reviews on, and every review so far (TMS-88). */
export function AccessReviewsTab() {
  const { t, locale } = useLocale();
  const query = useAccessReviewSettings();
  const save = useSaveAccessReviewSettings();
  const next = query.data?.next_run_at;

  return (
    <div className="space-y-4">
      <EntitySectionCard
        title={t("work.reviews.settings.title")}
        description={t("work.reviews.settings.description")}
      >
        {query.isLoading ? <Skeleton className="h-12" /> : null}
        {query.isError ? (
          <ErrorState
            title={t("common.error_generic")}
            description={t("work.reviews.settings.load_failed")}
            onRetry={() => void query.refetch()}
            retryLabel={t("common.retry")}
          />
        ) : null}
        {query.data ? (
          <div className="space-y-2">
            <div className="flex items-center gap-3">
              <Switch
                id="work-access-reviews"
                checked={query.data.enabled}
                disabled={save.isPending}
                onCheckedChange={(enabled) => save.mutate(enabled)}
              />
              <Label htmlFor="work-access-reviews">
                {t("work.reviews.settings.enabled")}
              </Label>
            </div>
            <p className="text-muted-foreground text-sm">
              {next
                ? t("work.reviews.settings.next", {
                    date: date(next, undefined, locale),
                  })
                : t("work.reviews.settings.off")}
            </p>
          </div>
        ) : null}
      </EntitySectionCard>
      <AccessReviewsCard history />
    </div>
  );
}
