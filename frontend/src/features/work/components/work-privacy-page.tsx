"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { PrivacyInventoryTab } from "@/features/work/components/privacy-inventory-tab";
import { PrivacyNoticesTab } from "@/features/work/components/privacy-notices-tab";
import { useLocale } from "@/providers/locale-provider";

const TABS = ["employee", "customer", "inventory"] as const;

/** `/work/privacy`: privacy notices and the personal data inventory (`?tab=`, TMS-82). */
export function WorkPrivacyPage() {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const param = useSearchParams().get("tab");
  const tab = TABS.find((value) => value === param) ?? "employee";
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
        <TabsList>
          {TABS.map((value) => (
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
        <TabsContent value="inventory">
          <PrivacyInventoryTab />
        </TabsContent>
      </Tabs>
    </EntityPage>
  );
}
