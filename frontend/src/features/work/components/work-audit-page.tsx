"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { AuditAlertRulesTab } from "@/features/work/components/audit-alert-rules-tab";
import { AuditAlertsTab } from "@/features/work/components/audit-alerts-tab";
import { AuditRecordsTab } from "@/features/work/components/audit-records-tab";
import { useMayReadAudit } from "@/features/work/hooks/use-audit";
import { useLocale } from "@/providers/locale-provider";

const TABS = ["records", "alerts", "rules"] as const;

/**
 * `/work/audit`: the audit log (TMS-81), the alarms made from it and their
 * rules (TMS-86); `?tab=`.
 */
export function WorkAuditPage() {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const mayRead = useMayReadAudit();
  const tab = TABS.find((value) => value === params.get("tab")) ?? "records";
  const title = t("work.audit.page_title");

  return (
    <EntityPage
      title={title}
      description={t("work.audit.page_description")}
      permission={permissions.tenant.work.access}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: title },
      ]}
    >
      {mayRead ? (
        <Tabs
          value={tab}
          onValueChange={(next) =>
            router.replace(
              next === "records" ? pathname : `${pathname}?tab=${next}`,
              { scroll: false },
            )
          }
          className="space-y-4"
        >
          <TabsList>
            {TABS.map((value) => (
              <TabsTrigger key={value} value={value}>
                {t(`work.audit.tabs.${value}`)}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="records">
            <AuditRecordsTab
              key={params.toString()}
              initial={{
                actor: params.get("actor") ?? undefined,
                from: params.get("from") ?? undefined,
                to: params.get("to") ?? undefined,
                reads: params.get("reads") ?? undefined,
              }}
            />
          </TabsContent>
          <TabsContent value="alerts">
            <AuditAlertsTab />
          </TabsContent>
          <TabsContent value="rules">
            <AuditAlertRulesTab />
          </TabsContent>
        </Tabs>
      ) : (
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.audit.forbidden")}
        />
      )}
    </EntityPage>
  );
}
