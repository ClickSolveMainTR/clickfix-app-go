"use client";

import { EntityPage } from "@/components/entity";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { WorkCalendarView } from "@/features/work/components/work-calendar-view";
import { useLocale } from "@/providers/locale-provider";

/** `/work/calendar`: every visible project on one calendar (TMS-35). */
export function WorkCalendarPage() {
  const { t } = useLocale();
  return (
    <EntityPage
      title={t("work.calendar.page_title")}
      description={t("work.calendar.page_description")}
      permission={permissions.tenant.work.access}
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: t("work.calendar.page_title") },
      ]}
    >
      <WorkCalendarView />
    </EntityPage>
  );
}
