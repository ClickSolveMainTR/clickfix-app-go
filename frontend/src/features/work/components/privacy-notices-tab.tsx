"use client";

import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { EntitySectionCard } from "@/components/entity";
import { MarkdownContent } from "@/components/markdown/markdown-content";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { permissions } from "@/config/permissions";
import { PrivacyPeopleCard } from "@/features/work/components/privacy-people-card";
import { PrivacyPublishDialog } from "@/features/work/components/privacy-publish-dialog";
import { usePrivacyNotices } from "@/features/work/hooks/use-privacy";
import type { WorkPrivacyAudience } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

/** The versions of one notice and who read them (TMS-82). */
export function PrivacyNoticesTab({
  audience,
}: {
  audience: WorkPrivacyAudience;
}) {
  const { t, locale } = useLocale();
  const { can } = usePermission();
  const query = usePrivacyNotices(audience);
  const [selected, setSelected] = useState("");
  const [publishing, setPublishing] = useState(false);

  if (query.isLoading) return <Skeleton className="h-80" />;
  if (query.isError || !query.data) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.privacy.load_failed")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  const versions = query.data.items;
  const current = versions[0];
  const shown = versions.find(({ uuid }) => uuid === selected) ?? current;
  // The list of customers names contacts.
  const mayListPeople =
    audience === "employee" || can(permissions.tenant.contacts.read);

  return (
    <div className="space-y-4">
      {audience === "customer" ? (
        <Alert>
          <AlertDescription>
            {t("work.privacy.customer_notice")}
          </AlertDescription>
        </Alert>
      ) : null}
      <EntitySectionCard
        title={shown?.title ?? t("work.privacy.none_title")}
        description={
          shown
            ? t("work.privacy.version_summary", {
                version: shown.version,
                date: datetime(shown.published_at, undefined, locale),
                read: shown.read_count,
              })
            : t(`work.privacy.none_${audience}`)
        }
        actions={
          <div className="flex flex-wrap gap-2">
            {versions.length > 1 ? (
              <Select
                value={shown?.uuid}
                onValueChange={(next) => setSelected(next)}
              >
                <SelectTrigger
                  className="h-8 w-auto"
                  aria-label={t("work.privacy.version_label")}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {versions.map(({ uuid, version }) => (
                    <SelectItem key={uuid} value={uuid}>
                      {t(
                        uuid === current?.uuid
                          ? "work.privacy.version_current"
                          : "work.privacy.version",
                        { version },
                      )}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : null}
            <Button type="button" size="sm" onClick={() => setPublishing(true)}>
              {t("work.privacy.publish")}
            </Button>
          </div>
        }
      >
        {shown ? (
          <MarkdownContent markdown={shown.body} className="text-sm" />
        ) : null}
      </EntitySectionCard>
      {shown && mayListPeople ? (
        <PrivacyPeopleCard
          key={shown.uuid}
          notice={shown.uuid}
          current={shown.uuid === current?.uuid}
        />
      ) : null}
      {publishing ? (
        <PrivacyPublishDialog
          audience={audience}
          current={current}
          onClose={() => {
            setPublishing(false);
            setSelected("");
          }}
        />
      ) : null}
    </div>
  );
}
