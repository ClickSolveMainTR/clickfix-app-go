"use client";

import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useDepartmentOptions } from "@/features/departments";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { AutomationsCard } from "@/features/work/components/automations-card";
import { CodeMapSettingsCard } from "@/features/work/components/code-map-settings-card";
import { ConfigEditor } from "@/features/work/components/config-editor";
import { EstimationCard } from "@/features/work/components/estimation-card";
import { MorningSummarySettingsCard } from "@/features/work/components/morning-summary-settings-card";
import { OverdueSettingsCard } from "@/features/work/components/overdue-settings-card";
import { useLocale } from "@/providers/locale-provider";

const COMPANY = "company";

/** `/work/settings`: what projects inherit from the company and their department (TMS-21). */
export function WorkSettingsPage() {
  const { t } = useLocale();
  const { active } = useActiveOrganization();
  const departmentOptions = useDepartmentOptions();
  const departments = departmentOptions.options;
  const [selected, setSelected] = useState(COMPANY);
  const title = t("work.config.page_title");

  return (
    <EntityPage
      title={title}
      description={t("work.config.page_description")}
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
      {departmentOptions.isError ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.config.departments_load_failed")}
          onRetry={() => void departmentOptions.refetch()}
        />
      ) : departments.length ? (
        <div className="flex flex-wrap items-center gap-3">
          <Label htmlFor="work-config-scope">{t("work.config.scope")}</Label>
          <Select value={selected} onValueChange={setSelected}>
            <SelectTrigger id="work-config-scope" className="w-64">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={COMPANY}>
                {t("work.config.scope_organization")}
              </SelectItem>
              {departments.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      ) : null}
      {selected === COMPANY ? (
        <>
          <CodeMapSettingsCard />
          <MorningSummarySettingsCard />
          <OverdueSettingsCard />
        </>
      ) : (
        <EstimationCard department={selected} />
      )}
      <ConfigEditor
        scope={
          selected === COMPANY
            ? { type: "organization", uuid: active?.uuid ?? "" }
            : { type: "department", uuid: selected }
        }
        parent={
          selected === COMPANY
            ? undefined
            : { type: "organization", uuid: active?.uuid ?? "" }
        }
      />
      {selected === COMPANY ? null : (
        <AutomationsCard
          key={selected}
          scope={{ type: "department", uuid: selected }}
        />
      )}
    </EntityPage>
  );
}
