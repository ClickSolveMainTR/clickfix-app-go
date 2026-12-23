"use client";

import { Briefcase } from "lucide-react";
import { notFound } from "next/navigation";

import { EmptyState } from "@/components/common/empty-state";
import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { EntityPage } from "@/components/entity";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

export function WorkPage() {
  const { t } = useLocale();
  const query = useWorkOverview();

  if (query.isError && isApiError(query.error) && query.error.isNotFound) {
    notFound();
  }

  return (
    <EntityPage
      title={t("work.page_title")}
      description={t("work.page_description")}
      permission={permissions.tenant.work.access}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title") },
      ]}
    >
      {query.isLoading ? (
        <Loading label={t("common.loading")} />
      ) : query.isError ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.unavailable")}
          onRetry={() => void query.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : (
        <EmptyState
          icon={<Briefcase className="text-signal size-5" />}
          title={t("work.empty_title")}
          description={t("work.empty_description")}
        />
      )}
    </EntityPage>
  );
}
