"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { PrivacyInventoryTab } from "@/features/work/components/privacy-inventory-tab";
import { PrivacyNoticesTab } from "@/features/work/components/privacy-notices-tab";
import { PrivacyRequestsTab } from "@/features/work/components/privacy-requests-tab";
import { PrivacyRetentionTab } from "@/features/work/components/privacy-retention-tab";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const TABS = [
  "employee",
  "customer",
  "retention",
  "requests",
  "inventory",
] as const;

/**
 * `/work/privacy` (`?tab=`): privacy notices, the personal data inventory
 * (TMS-82), retention (TMS-83) and the requests of employees (TMS-84).
 */
export function WorkPrivacyPage() {
  const { t } = useLocale();
  const { can } = usePermission();
  const router = useRouter();
  const pathname = usePathname();
  const param = useSearchParams().get("tab");
  const tabs = TABS.filter(
    (value) => value !== "requests" || can(permissions.tenant.settings.write),
  );
  const tab = tabs.find((value) => value === param) ?? "employee";
  const title = t("work.privacy.page_title");

  return (
    <EntityPage
      title={title}
      description={t("work.privacy.page_description")}
      permission={permissions.tenant.work.admin}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.privacy.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: title },
      ]}
    >
      <Tabs
        value={tab}
        onValueChange={(next) =>
          router.replace(
            next === "employee" ? pathname : `${pathname}?tab=${next}`,
            { scroll: false },
          )
        }
        className="space-y-4"
      >
        <TabsList className="h-auto max-w-full flex-wrap justify-start">
          {tabs.map((value) => (
            <TabsTrigger key={value} value={value}>
              {t(`work.privacy.tabs.${value}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="employee">
          <PrivacyNoticesTab audience="employee" />
        </TabsContent>
        <TabsContent value="customer">
          <PrivacyNoticesTab audience="customer" />
        </TabsContent>
        <TabsContent value="retention">
          <PrivacyRetentionTab />
        </TabsContent>
        <TabsContent value="inventory">
          <PrivacyInventoryTab />
        </TabsContent>
        {tabs.includes("requests") ? (
          <TabsContent value="requests">
            <PrivacyRequestsTab />
          </TabsContent>
        ) : null}
      </Tabs>
    </EntityPage>
  );
}
