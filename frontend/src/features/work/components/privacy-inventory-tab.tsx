"use client";

import { ErrorState } from "@/components/common/error-state";
import { EntitySectionCard } from "@/components/entity";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { usePrivacyInventory } from "@/features/work/hooks/use-privacy";
import { useLocale } from "@/providers/locale-provider";

/** Which table holds which personal data (TMS-82); the list lives in the backend. */
export function PrivacyInventoryTab() {
  const { t } = useLocale();
  const query = usePrivacyInventory();
  if (query.isLoading) return <Skeleton className="h-80" />;
  if (query.isError || !query.data) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.privacy.inventory.load_failed")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  const { items, without_personal_data: others } = query.data;
  const purposes = [...new Set(items.map(({ purpose }) => purpose))];

  return (
    <div className="space-y-4">
      <Alert>
        <AlertDescription>{t("work.privacy.inventory.draft")}</AlertDescription>
      </Alert>
      {purposes.map((purpose) => (
        <EntitySectionCard
          key={purpose}
          title={t(`work.privacy.inventory.purposes.${purpose}`)}
        >
          <ul className="divide-y">
            {items
              .filter((item) => item.purpose === purpose)
              .map((item) => (
                <li
                  key={item.table}
                  className="space-y-2 py-3 first:pt-0 last:pb-0"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <code className="text-sm font-medium break-all">
                      {item.table}
                    </code>
                    {item.subjects.map((subject) => (
                      <Badge key={subject} variant="outline">
                        {t(`work.privacy.inventory.subjects.${subject}`)}
                      </Badge>
                    ))}
                  </div>
                  <p className="text-muted-foreground text-xs break-words">
                    {item.columns.join(", ")}
                  </p>
                  <p className="text-xs">
                    {t("work.privacy.inventory.basis", {
                      basis: t(
                        `work.privacy.inventory.bases.${item.legal_basis}`,
                      ),
                    })}
                  </p>
                </li>
              ))}
          </ul>
        </EntitySectionCard>
      ))}
      <EntitySectionCard title={t("work.privacy.inventory.without")}>
        <p className="text-muted-foreground text-xs break-words">
          {others.join(", ")}
        </p>
      </EntitySectionCard>
    </div>
  );
}
