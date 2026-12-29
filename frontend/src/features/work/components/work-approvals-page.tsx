"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { AccessRequestsCard } from "@/features/work/components/access-requests-card";
import { AccessReviewsCard } from "@/features/work/components/access-reviews-card";
import { ChatReviewsCard } from "@/features/work/components/chat-reviews-card";
import { MCPApprovalsCard } from "@/features/work/components/mcp-approvals-card";
import { useLocale } from "@/providers/locale-provider";

const TABS = ["to_decide", "mine"] as const;

/**
 * `/work/approvals`: what waits for the caller's decision and what they asked
 * for (`?tab=mine`, TMS-63). Every kind of approval adds its own card here.
 */
export function WorkApprovalsPage() {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const param = useSearchParams().get("tab");
  const tab = TABS.find((value) => value === param) ?? "to_decide";
  const title = t("work.approvals.page_title");

  return (
    <EntityPage
      title={title}
      description={t("work.approvals.page_description")}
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
      <Tabs
        value={tab}
        onValueChange={(next) =>
          router.replace(
            next === "to_decide" ? pathname : `${pathname}?tab=${next}`,
            { scroll: false },
          )
        }
        className="space-y-4"
      >
        <TabsList>
          {TABS.map((value) => (
            <TabsTrigger key={value} value={value}>
              {t(`work.approvals.tabs.${value}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        {TABS.map((value) => (
          <TabsContent key={value} value={value} className="space-y-4">
            <AccessRequestsCard box={value} />
            {value === "to_decide" ? <AccessReviewsCard /> : null}
            <ChatReviewsCard box={value} />
            {/* The caller decides on their own MCP requests (TMS-66, TMS-70). */}
            {value === "to_decide" ? <MCPApprovalsCard /> : null}
          </TabsContent>
        ))}
      </Tabs>
    </EntityPage>
  );
}
