"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { AccessExplainerTab } from "@/features/work/components/access-explainer-tab";
import { AccessReviewsTab } from "@/features/work/components/access-reviews-tab";
import { BreakGlassBanner } from "@/features/work/components/break-glass-banner";
import { BreakGlassTab } from "@/features/work/components/break-glass-tab";
import { CustomRolesTab } from "@/features/work/components/custom-roles-tab";
import { RoleAssignmentsTab } from "@/features/work/components/role-assignments-tab";
import { useMayBreakGlass } from "@/features/work/hooks/use-access";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const TABS = {
  access: AccessExplainerTab,
  roles: RoleAssignmentsTab,
  custom: CustomRolesTab,
  "break-glass": BreakGlassTab,
  reviews: AccessReviewsTab,
};
type Tab = keyof typeof TABS;

/** `/work/access`: who can see what and why, roles and break-glass access (`?tab=`, TMS-14). */
export function WorkAccessPage() {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const param = useSearchParams().get("tab");
  const overview = useWorkOverview();
  const mayBreakGlass = useMayBreakGlass();
  const { can } = usePermission();
  const mayManageRoles = Boolean(overview.data?.can_manage_roles);
  const shown: Record<Tab, boolean> = {
    access: true,
    roles: mayManageRoles,
    custom: mayManageRoles,
    "break-glass": mayBreakGlass,
    reviews: can(permissions.tenant.work.admin),
  };
  const tabs = (Object.keys(TABS) as Tab[]).filter((value) => shown[value]);
  const tab = tabs.find((value) => value === param) ?? "access";
  const title = t("work.access.page_title");

  return (
    <EntityPage
      title={title}
      description={t("work.access.page_description")}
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
      <BreakGlassBanner />
      <Tabs
        value={tab}
        onValueChange={(next) =>
          router.replace(
            next === "access" ? pathname : `${pathname}?tab=${next}`,
            { scroll: false },
          )
        }
        className="space-y-4"
      >
        <TabsList className="h-auto! max-w-full flex-wrap justify-start">
          {tabs.map((value) => (
            <TabsTrigger key={value} value={value} className="h-7 flex-none">
              {t(`work.access.tabs.${value}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        {tabs.map((value) => {
          const Content = TABS[value];
          return (
            <TabsContent key={value} value={value}>
              <Content />
            </TabsContent>
          );
        })}
      </Tabs>
    </EntityPage>
  );
}
