"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useCallback, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { EntityPage } from "@/components/entity";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useDepartmentOptions } from "@/features/departments/hooks/use-departments";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  BurndownCard,
  GoalsCard,
  ProjectsCard,
  SlaCard,
  SummaryCards,
  TrendCard,
  WorkloadCard,
} from "@/features/work/components/dashboard-cards";
import { WorkExportMenu } from "@/features/work/components/work-export-menu";
import {
  useDashboard,
  useDepartmentReport,
  useProjectReport,
  type DashboardTarget,
} from "@/features/work/hooks/use-dashboard";
import { projectsService } from "@/features/work/services/projects.service";
import type { WorkDashboardDays } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const DAYS: WorkDashboardDays[] = [7, 30, 90];
const SECTIONS = ["summary", "trend", "sla", "workload"] as const;

/**
 * `/work/dashboard`: performance, SLA compliance, workload, burndown and goal
 * progress of a department or a project (TMS-79). `?department=` or
 * `?project=` picks which.
 */
export function WorkDashboardPage() {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const slug = useActiveOrganization().active?.slug ?? "";
  const departments = useDepartmentOptions();
  const [days, setDays] = useState<WorkDashboardDays>(30);

  const project = params.get("project") ?? "";
  const scope: DashboardTarget["scope"] =
    project || params.get("scope") === "project" ? "project" : "department";
  const department =
    params.get("department") ?? departments.options[0]?.value ?? "";
  const uuid = scope === "project" ? project : department;

  const go = (query: string) => router.replace(`${pathname}?${query}`);
  const departmentReport = useDepartmentReport(
    scope === "department" ? uuid : "",
  );
  const projectReport = useProjectReport(scope === "project" ? uuid : "");
  const report = scope === "project" ? projectReport : departmentReport;
  const dashboard = useDashboard({ scope, uuid }, days);

  const searchProjects = useCallback(
    async (q: string) => {
      const page = await projectsService.list(
        slug,
        { limit: 20, offset: 0, q: q || undefined },
        { silent: true },
      );
      return page.items.map((item) => ({
        value: item.uuid,
        label: `${item.key} ${item.name}`,
      }));
    },
    [slug],
  );
  const picked = projectReport.data?.project;

  return (
    <EntityPage
      title={t("work.dashboard.page_title")}
      description={t("work.dashboard.page_description")}
      permission={permissions.tenant.work.access}
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: t("work.dashboard.page_title") },
      ]}
    >
      <div className="flex flex-wrap items-center gap-2">
        <Tabs
          value={scope}
          onValueChange={(next) => go(`scope=${next}`)}
          className="mr-2"
        >
          <TabsList>
            <TabsTrigger value="department">
              {t("work.dashboard.scope.department")}
            </TabsTrigger>
            <TabsTrigger value="project">
              {t("work.dashboard.scope.project")}
            </TabsTrigger>
          </TabsList>
        </Tabs>
        {scope === "department" ? (
          <Select
            value={department}
            onValueChange={(next) => go(`department=${next}`)}
          >
            <SelectTrigger
              className="w-64"
              aria-label={t("work.dashboard.pick_department")}
            >
              <SelectValue placeholder={t("work.dashboard.pick_department")} />
            </SelectTrigger>
            <SelectContent>
              {departments.options.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <AsyncCombobox
            className="w-64"
            value={project || undefined}
            onValueChange={(next) =>
              go(next ? `project=${next}` : "scope=project")
            }
            loadOptions={searchProjects}
            initialOptions={
              picked
                ? [
                    {
                      value: picked.uuid,
                      label: `${picked.key} ${picked.name}`,
                    },
                  ]
                : undefined
            }
            placeholder={t("work.dashboard.pick_project")}
          />
        )}
        <Select
          value={String(days)}
          onValueChange={(next) => setDays(Number(next) as WorkDashboardDays)}
        >
          <SelectTrigger
            className="w-40"
            aria-label={t("work.dashboard.period")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {DAYS.map((value) => (
              <SelectItem key={value} value={String(value)}>
                {t("work.dashboard.days", { count: value })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {report.data && dashboard.data ? (
          <WorkExportMenu
            path={`/v1/work/${scope}s/{uuid}/dashboard/export`}
            uuid={uuid}
            query={{ days: String(days) }}
            sections={SECTIONS}
          />
        ) : null}
      </div>

      {!uuid ? (
        <p className="text-muted-foreground text-sm">
          {t(`work.dashboard.choose_${scope}`)}
        </p>
      ) : report.isError || dashboard.isError ? (
        <ErrorState
          title={t("work.dashboard.load_failed")}
          onRetry={() => {
            void report.refetch();
            void dashboard.refetch();
          }}
        />
      ) : !report.data || !dashboard.data ? (
        <Loading label={t("common.loading")} />
      ) : (
        <div className="space-y-4">
          <SummaryCards report={report.data} />
          <div className="grid gap-4 lg:grid-cols-2">
            <TrendCard data={dashboard.data.trend} />
            <SlaCard sla={dashboard.data.sla} />
            {scope === "project" ? <BurndownCard project={uuid} /> : null}
            {"projects" in report.data ? (
              <ProjectsCard
                projects={report.data.projects}
                onPick={(next) => go(`project=${next}`)}
              />
            ) : null}
            <WorkloadCard dashboard={dashboard.data} />
            <GoalsCard
              of={
                "projects" in report.data
                  ? {
                      department: uuid,
                      projects: report.data.projects.map((p) => p.project.uuid),
                    }
                  : { project: uuid }
              }
            />
          </div>
        </div>
      )}
    </EntityPage>
  );
}
